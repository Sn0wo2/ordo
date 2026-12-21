// Package ordo provides typed configuration loading from optional formatters.
// A Loader builds immutable snapshots, while a Store publishes reloads safely.
package ordo

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"reflect"
	"slices"
	"sync/atomic"
)

type Origin struct {
	Name    string
	Format  string
	Skipped bool
}

type Formatter[T any] interface {
	Load(ctx context.Context, dst *T) (Origin, error)
}

type Saver[T any] interface {
	Save(ctx context.Context, src *T) error
}

type Watcher interface {
	Watch(ctx context.Context, notify func()) (io.Closer, error)
}

type optional[T any] struct{ Formatter[T] }

func Optional[T any](f Formatter[T]) Formatter[T] { return optional[T]{f} }

func (o optional[T]) Load(ctx context.Context, dst *T) (Origin, error) {
	if o.Formatter == nil {
		return Origin{}, errors.New("ordo: nil optional formatter")
	}

	origin, err := o.Formatter.Load(ctx, dst)
	if _, failed := errors.AsType[*LoadError](err); failed {
		return origin, err
	}

	if errors.Is(err, fs.ErrNotExist) && ctx.Err() == nil {
		for cause := err; cause != nil; cause = errors.Unwrap(cause) {
			if _, joined := cause.(interface{ Unwrap() []error }); joined {
				return origin, err
			}
		}

		origin.Skipped = true

		return origin, nil
	}

	return origin, err
}

func (o optional[T]) Watch(ctx context.Context, notify func()) (io.Closer, error) {
	if w, ok := o.Formatter.(Watcher); ok {
		return w.Watch(ctx, notify)
	}

	return nil, errors.ErrUnsupported
}

type Snapshot[T any] struct {
	Value   T
	Version uint64
	Origins []Origin
}

type Event[T any] struct {
	Before, After *Snapshot[T]
	Err           error
}

type Step[T any] func(context.Context, *T) error

type Loader[T any] struct {
	Layers                       []Formatter[T]
	Defaults                     func() T
	Merge                        func(context.Context, *T, Formatter[T]) (Origin, error)
	Migrate, Transform, Validate Step[T]
	Equal                        func(*T, *T) bool
	OnChange                     func(context.Context, Event[T])
}

type Store[T any] struct {
	loader   Loader[T]
	gate     chan struct{}
	current  atomic.Pointer[Snapshot[T]]
	watching atomic.Bool
}

func New[T any](loader Loader[T]) *Store[T] {
	loader.Layers = slices.Clone(loader.Layers)

	return &Store[T]{loader: loader, gate: make(chan struct{}, 1)}
}

type LoadError struct {
	Stage  string
	Origin Origin
	Err    error
}

func (e *LoadError) Error() string {
	if e.Origin.Name != "" {
		return fmt.Sprintf("ordo: %s %q (%s) failed", e.Stage, e.Origin.Name, e.Origin.Format)
	}

	return "ordo: " + e.Stage + " failed"
}

func (e *LoadError) Unwrap() error { return e.Err }

func (l Loader[T]) Load(ctx context.Context) (*Snapshot[T], error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	s := &Snapshot[T]{Version: 1, Origins: make([]Origin, 0, len(l.Layers))}
	if l.Defaults != nil {
		s.Value = l.Defaults()
	}

	for i, f := range l.Layers {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		if f == nil {
			return nil, fmt.Errorf("ordo: nil layer %d", i)
		}

		var (
			origin Origin
			err    error
		)
		if l.Merge != nil {
			origin, err = l.Merge(ctx, &s.Value, f)
		} else {
			origin, err = f.Load(ctx, &s.Value)
		}

		if err != nil {
			return nil, &LoadError{Stage: fmt.Sprintf("layer %d", i), Origin: origin, Err: err}
		}

		s.Origins = append(s.Origins, origin)
	}

	for _, step := range [...]struct {
		name string
		run  Step[T]
	}{{"migrate", l.Migrate}, {"transform", l.Transform}, {"validate", l.Validate}} {
		if step.run == nil {
			continue
		}

		if err := ctx.Err(); err != nil {
			return nil, err
		}

		if err := step.run(ctx, &s.Value); err != nil {
			return nil, &LoadError{Stage: step.name, Err: err}
		}
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return s, nil
}

func (s *Store[T]) Snapshot() *Snapshot[T] { return s.current.Load() }

func (s *Store[T]) Reload(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case s.gate <- struct{}{}:
	}

	defer func() { <-s.gate }()

	prev := s.Snapshot()

	next, err := s.loader.Load(ctx)
	if err == nil && prev != nil {
		next.Version = prev.Version + 1
		if slices.Equal(prev.Origins, next.Origins) {
			equal := s.loader.Equal
			if equal == nil {
				equal = func(a, b *T) bool { return reflect.DeepEqual(a, b) }
			}

			if equal(&prev.Value, &next.Value) {
				return ctx.Err()
			}
		}
	}

	if err == nil {
		err = ctx.Err()
	}

	if err == nil {
		s.current.Store(next)
	} else {
		next = prev
	}

	if s.loader.OnChange != nil {
		s.loader.OnChange(ctx, Event[T]{Before: prev, After: next, Err: err})
	}

	return err
}

func (s *Store[T]) Save(ctx context.Context, target Saver[T]) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	snap := s.Snapshot()
	if snap == nil || target == nil {
		return errors.New("ordo: save requires a snapshot and a target")
	}

	return target.Save(ctx, &snap.Value)
}

type subscription struct {
	cancel context.CancelFunc
	done   chan struct{}
	err    error
}

func (w *subscription) Close() error {
	w.cancel()
	<-w.done

	return w.err
}

func (s *Store[T]) Watch(parent context.Context) (io.Closer, error) {
	if err := parent.Err(); err != nil {
		return nil, err
	}

	if !s.watching.CompareAndSwap(false, true) {
		return nil, errors.New("ordo: already watching")
	}

	ctx, cancel := context.WithCancel(parent)
	w := &subscription{cancel: cancel, done: make(chan struct{})}

	var handles []io.Closer

	stop := func() {
		cancel()

		for _, h := range slices.Backward(handles) {
			w.err = errors.Join(w.err, h.Close())
		}

		s.watching.Store(false)
		close(w.done)
	}
	changes := make(chan struct{}, 1)
	notify := func() {
		select {
		case changes <- struct{}{}:
		default:
		}
	}

	for _, layer := range s.loader.Layers {
		provider, ok := layer.(Watcher)
		if !ok {
			continue
		}

		h, err := provider.Watch(ctx, notify)
		if errors.Is(err, errors.ErrUnsupported) && h == nil {
			continue
		}

		if h != nil {
			handles = append(handles, h)
		}

		if err != nil {
			stop()

			return nil, errors.Join(err, w.err)
		}
	}

	if len(handles) == 0 {
		stop()

		return nil, errors.New("ordo: no watchable layers")
	}

	if err := s.Reload(ctx); err != nil {
		stop()

		return nil, errors.Join(err, w.err)
	}

	go func() {
		defer stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-changes:
				if ctx.Err() != nil {
					return
				}

				_ = s.Reload(ctx)
			}
		}
	}()

	return w, nil
}
