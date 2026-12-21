package ordo

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type Codec[T any] struct {
	Name       string
	Extensions []string
	Priority   int
	Match      func([]byte) bool
	Decode     func([]byte, *T) error
	Encode     func(*T) ([]byte, error)
}

type Input interface {
	Name() string
	Read(ctx context.Context) ([]byte, error)
}

type Output interface {
	Write(ctx context.Context, data []byte) error
}

type Document[T any] struct {
	input  Input
	codecs []Codec[T]
}

func From[T any](in Input, codecs ...Codec[T]) Document[T] {
	ordered := slices.Clone(codecs)
	slices.SortStableFunc(ordered, func(a, b Codec[T]) int { return cmp.Compare(a.Priority, b.Priority) })

	return Document[T]{input: in, codecs: ordered}
}

func (d Document[T]) Watch(ctx context.Context, notify func()) (io.Closer, error) {
	if w, ok := d.input.(Watcher); ok {
		return w.Watch(ctx, notify)
	}

	return nil, errors.ErrUnsupported
}

func (d Document[T]) Load(ctx context.Context, dst *T) (Origin, error) {
	var origin Origin
	if err := ctx.Err(); err != nil {
		return origin, err
	}

	if d.input == nil || dst == nil || len(d.codecs) == 0 {
		return origin, errors.New("ordo: input, destination and codec required")
	}

	origin.Name = d.input.Name()

	data, err := d.input.Read(ctx)
	if err != nil {
		return origin, err
	}

	if err = ctx.Err(); err != nil {
		return origin, err
	}

	selected := &d.codecs[0]
	if len(d.codecs) > 1 {
		ext := filepath.Ext(origin.Name)

		index := slices.IndexFunc(d.codecs, func(c Codec[T]) bool {
			return slices.ContainsFunc(c.Extensions, func(e string) bool { return strings.EqualFold(e, ext) })
		})
		if index < 0 {
			trimmed := bytes.TrimSpace(data)
			index = slices.IndexFunc(d.codecs, func(c Codec[T]) bool { return c.Match != nil && c.Match(trimmed) })
		}

		if index < 0 {
			return origin, fmt.Errorf("ordo: no matching codec for %q", origin.Name)
		}

		selected = &d.codecs[index]
	}

	origin.Format = selected.Name
	if selected.Decode == nil {
		return origin, errors.New("ordo: missing decoder")
	}

	if err = selected.Decode(data, dst); err != nil {
		return origin, &LoadError{Stage: "decode", Origin: origin, Err: err}
	}

	return origin, ctx.Err()
}

type Target[T any] struct {
	Output Output
	Codec  Codec[T]
}

func To[T any](out Output, c Codec[T]) Target[T] { return Target[T]{Output: out, Codec: c} }

func (t Target[T]) Save(ctx context.Context, src *T) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	if t.Output == nil || t.Codec.Encode == nil || src == nil {
		return errors.New("ordo: output, value and encoder required")
	}

	data, err := t.Codec.Encode(src)
	if err != nil {
		return &LoadError{Stage: "encode", Origin: Origin{Format: t.Codec.Name}, Err: err}
	}

	if err = ctx.Err(); err != nil {
		return err
	}

	return t.Output.Write(ctx, data)
}

func Search[T any](ctx context.Context, paths []string, codecs ...Codec[T]) (File, error) {
	ordered := slices.Clone(codecs)
	slices.SortStableFunc(ordered, func(a, b Codec[T]) int { return cmp.Compare(a.Priority, b.Priority) })

	for _, path := range paths {
		candidates := []string{path}

		for _, c := range ordered {
			for _, ext := range c.Extensions {
				candidates = append(candidates, path+ext)
			}
		}

		for _, candidate := range candidates {
			if err := ctx.Err(); err != nil {
				return "", err
			}

			info, err := os.Stat(candidate)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}

			if err != nil {
				return "", err
			}

			if info.Mode().IsRegular() {
				return File(candidate), nil
			}
		}
	}

	return "", fs.ErrNotExist
}
