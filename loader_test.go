package ordo_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Sn0wo2/ordo"
	"github.com/Sn0wo2/ordo/format/fn"
	"github.com/Sn0wo2/ordo/format/json"
	"github.com/Sn0wo2/ordo/format/value"
	"github.com/Sn0wo2/ordo/format/xml"
)

type config struct {
	Port    int
	Enabled bool
	Note    string
	List    []int
	Labels  map[string]int
	Limit   *int
}

func TestMerge(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	defaults := func() config {
		return config{Port: 80, Enabled: true, Note: "keep", List: []int{1}, Labels: map[string]int{"kept": 1}, Limit: new(7)}
	}

	var order []string

	step := func(name string) ordo.Step[config] {
		return func(context.Context, *config) error {
			order = append(order, name)

			return nil
		}
	}
	l := ordo.Loader[config]{
		Defaults: defaults,
		Layers: []ordo.Formatter[config]{
			ordo.Optional(ordo.From(ordo.FS{FS: fstest.MapFS{}, Path: "missing.json"}, json.New[config]())),
			ordo.From(ordo.Bytes(`{"Enabled":false,"List":[],"Labels":{},"Limit":null}`), json.Strict[config]()),
			ordo.From(ordo.Reader(strings.NewReader(`{"Port":0}`)), json.New[config]()),
		},
		Merge: func(ctx context.Context, v *config, f ordo.Formatter[config]) (ordo.Origin, error) {
			order = append(order, "layer")

			return f.Load(ctx, v)
		},
		Migrate: step("migrate"), Transform: step("transform"), Validate: step("validate"),
	}

	for range 2 {
		order = nil

		s, err := l.Load(ctx)
		if err != nil {
			t.Fatal(err)
		}

		if !reflect.DeepEqual(s.Value, config{Note: "keep", List: []int{}, Labels: map[string]int{"kept": 1}}) || !s.Origins[0].Skipped || s.Origins[1].Format != "json" {
			t.Fatalf("%+v", s)
		}

		if strings.Join(order, ",") != "layer,layer,layer,migrate,transform,validate" {
			t.Fatal(order)
		}
	}
}

func TestSelection(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	var calls int

	first := json.New[config]()
	first.Priority = 1
	first.Decode = func(b []byte, v *config) error {
		calls++

		return json.New[config]().Decode(b, v)
	}

	for _, in := range []ordo.Input{ordo.FS{FS: fstest.MapFS{"a.JSON": {Data: []byte(`{"Port":7}`)}}, Path: "a.JSON"}, ordo.Bytes(`{"Port":7}`)} {
		var c config

		_, err := ordo.From(in, xml.New[config](), json.New[config](), first).Load(ctx, &c)
		if err != nil || c.Port != 7 {
			t.Fatal(c, err)
		}
	}

	if calls != 2 {
		t.Fatal(calls)
	}

	l := ordo.Loader[config]{Layers: []ordo.Formatter[config]{ordo.Optional(ordo.From(ordo.Bytes(`{"Unknown":"secret"}`), json.Strict[config](), xml.New[config]()))}}
	if s, err := l.Load(ctx); s != nil || err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatal(s, err)
	}

	first.Decode = func(_ []byte, v *config) error {
		v.Port = 9

		return fs.ErrNotExist
	}

	l.Layers[0] = ordo.Optional(ordo.From(ordo.Bytes(""), first))
	if s, err := l.Load(ctx); s != nil || !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(s, err)
	}
}

func TestReload(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	bad := errors.New("private value")

	var (
		count  atomic.Int64
		events []ordo.Event[config]
	)

	s := ordo.New(ordo.Loader[config]{
		Layers: []ordo.Formatter[config]{
			value.Value[config](func() config { return config{List: []int{10}, Labels: map[string]int{}} }),
			fn.Func[config](func(_ context.Context, c *config) error {
				c.Port = int(count.Load())
				c.List[0] = c.Port
				c.Labels["n"] = c.Port

				return nil
			}),
		},
		Validate: func(_ context.Context, c *config) error {
			if c.Port == 2 {
				return bad
			}

			return nil
		},
		OnChange: func(_ context.Context, e ordo.Event[config]) { events = append(events, e) },
	})
	if s.Snapshot() != nil {
		t.Fatal("premature publication")
	}

	for range 2 {
		if err := s.Reload(ctx); err != nil {
			t.Fatal(err)
		}
	}

	before := s.Snapshot()

	count.Store(2)

	if err := s.Reload(ctx); !errors.Is(err, bad) || strings.Contains(err.Error(), "private") {
		t.Fatal(err)
	}

	if s.Snapshot() != before || len(events) != 2 || events[1].After != before || events[1].Err == nil {
		t.Fatal(events)
	}

	count.Store(3)

	if err := s.Reload(ctx); err != nil {
		t.Fatal(err)
	}

	if before.Value.List[0] != 0 || before.Value.Labels["n"] != 0 || s.Snapshot().Version != 2 {
		t.Fatal(before)
	}

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 100 {
				count.Add(1)

				if err := s.Reload(ctx); err != nil {
					t.Error(err)

					return
				}

				c := s.Snapshot().Value
				if c.Port != c.List[0] || c.Port != c.Labels["n"] {
					t.Error(c)

					return
				}
			}
		})
	}

	wg.Wait()
}

func TestCanceledReload(t *testing.T) {
	t.Parallel()

	entered, release := make(chan struct{}), make(chan struct{})
	s := ordo.New(ordo.Loader[int]{Validate: func(context.Context, *int) error {
		close(entered)
		<-release

		return nil
	}})

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	done := make(chan error, 1)
	go func() { done <- s.Reload(ctx) }()

	<-entered
	cancel()

	if err := s.Reload(ctx); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}

	close(release)

	if err := <-done; !errors.Is(err, context.Canceled) || s.Snapshot() != nil {
		t.Fatal(err)
	}
}

type shortWriter struct{}

func (shortWriter) Write([]byte) (int, error) { return 0, nil }

func TestSave(t *testing.T) {
	type config struct{ Port int }

	t.Parallel()
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "nested", "app")
	f := ordo.File(path + ".json")
	s := ordo.New(ordo.Loader[config]{Layers: []ordo.Formatter[config]{
		ordo.From(ordo.Bytes("<config><Port>42</Port></config>"), xml.New[config]()),
	}})

	target := ordo.To(f, json.New[config]())
	if err := s.Save(ctx, target); err == nil {
		t.Fatal("saved empty store")
	}

	if err := s.Reload(ctx); err != nil {
		t.Fatal(err)
	}

	if err := s.Save(ctx, target); err != nil {
		t.Fatal(err)
	}

	mode := fs.FileMode(0o600)
	if runtime.GOOS != "windows" {
		mode = 0o400
	}

	if err := os.Chmod(f.Name(), mode); err != nil {
		t.Fatal(err)
	}

	if err := s.Save(ctx, target); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(f.Name())
	if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != mode {
		t.Fatal(info, err)
	}

	file, err := ordo.Search(ctx, []string{path}, xml.New[config](), json.New[config]())
	if err != nil || file != f {
		t.Fatal(file, err)
	}

	var got config
	if _, err := ordo.From(file, json.New[config]()).Load(ctx, &got); err != nil || got.Port != 42 {
		t.Fatal(got, err)
	}

	if err := s.Save(ctx, ordo.To(ordo.Writer(shortWriter{}), json.New[config]())); !errors.Is(err, io.ErrShortWrite) {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	if err := s.Save(ctx, ordo.To(ordo.Writer(&buf), xml.New[config]())); err != nil || !strings.Contains(buf.String(), "<Port>42</Port>") {
		t.Fatal(buf.String(), err)
	}
}

func TestFileWatch(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	f := ordo.File(filepath.Join(t.TempDir(), "test.json"))
	events := make(chan ordo.Event[config], 10)
	s := ordo.New(ordo.Loader[config]{
		Layers:   []ordo.Formatter[config]{ordo.Optional(ordo.From(f, json.Strict[config]()))},
		OnChange: func(_ context.Context, e ordo.Event[config]) { events <- e },
	})

	h, err := s.Watch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := h.Close(); err != nil {
			t.Error(err)
		}
	}()

	if _, err = s.Watch(ctx); err == nil {
		t.Fatal("duplicate watch")
	}

	next := func() ordo.Event[config] {
		select {
		case e := <-events:
			return e
		case <-ctx.Done():
			t.Fatal(ctx.Err())

			return ordo.Event[config]{}
		}
	}
	if !next().After.Origins[0].Skipped {
		t.Fatal("not skipped")
	}

	for i, text := range []string{`{"Port":1}`, `{`, `{"Port":2}`} {
		if err = f.Write(ctx, []byte(text)); err != nil {
			t.Fatal(err)
		}

		e := next()
		if i == 1 {
			if e.Err == nil || e.Before != e.After {
				t.Fatal(e)
			}
		} else if e.Err != nil || e.After.Value.Port != 1+i/2 {
			t.Fatal(e)
		}
	}

	if err = os.Remove(f.Name()); err != nil {
		t.Fatal(err)
	}

	if !next().After.Origins[0].Skipped {
		t.Fatal("not removed")
	}

	cancel()

	for range 2 {
		if err = h.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func ExampleStore() {
	type Config struct{ Port int }

	store := ordo.New(ordo.Loader[Config]{
		Defaults: func() Config { return Config{Port: 8080} },
		Layers:   []ordo.Formatter[Config]{ordo.From(ordo.Bytes(`{"Port":0}`), json.Strict[Config]())},
	})
	if err := store.Reload(context.Background()); err != nil {
		panic(err)
	}

	fmt.Println(store.Snapshot().Value.Port)
	// Output: 0
}

func BenchmarkSnapshot(b *testing.B) {
	s := ordo.New(ordo.Loader[config]{})
	if err := s.Reload(b.Context()); err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()

	for b.Loop() {
		_ = s.Snapshot()
	}
}

func BenchmarkLoad(b *testing.B) {
	loader := ordo.Loader[config]{Layers: []ordo.Formatter[config]{ordo.From(ordo.Bytes(`{"Port":80,"Enabled":true}`), json.Strict[config]())}}
	ctx := b.Context()
	b.ReportAllocs()

	for b.Loop() {
		if _, err := loader.Load(ctx); err != nil {
			b.Fatal(err)
		}
	}
}

type watchLayer struct {
	startErr, closeErr error
	closed             atomic.Int32
}

func (w *watchLayer) Load(ctx context.Context, _ *int) (ordo.Origin, error) {
	return ordo.Origin{Name: "custom"}, ctx.Err()
}

func (w *watchLayer) Watch(_ context.Context, _ func()) (io.Closer, error) {
	if w.startErr != nil {
		return nil, w.startErr
	}

	return w, nil
}

func (w *watchLayer) Close() error {
	w.closed.Add(1)

	return w.closeErr
}

func TestWatchOwnership(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	closeErr, startErr := errors.New("close"), errors.New("start")
	first := &watchLayer{closeErr: closeErr}
	second := &watchLayer{startErr: startErr}

	s := ordo.New(ordo.Loader[int]{Layers: []ordo.Formatter[int]{first, second}})
	if _, err := s.Watch(ctx); !errors.Is(err, startErr) || !errors.Is(err, closeErr) || first.closed.Load() != 1 || second.closed.Load() != 0 {
		t.Fatal(err)
	}

	second.startErr = nil

	h, err := s.Watch(ctx)
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if err := h.Close(); !errors.Is(err, closeErr) {
				t.Error(err)
			}
		})
	}

	wg.Wait()

	if first.closed.Load() != 2 || second.closed.Load() != 1 {
		t.Fatal("incorrect resource ownership")
	}
}

func TestOptionalErrors(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	fail := errors.New("cleanup failed")
	layer := ordo.Optional(fn.Func[int](func(context.Context, *int) error { return errors.Join(fs.ErrNotExist, fail) }))

	var v int
	if _, err := layer.Load(ctx, &v); !errors.Is(err, fail) {
		t.Fatal(err)
	}
}

func TestSaveRollback(t *testing.T) {
	t.Parallel()
	file := ordo.File(filepath.Join(t.TempDir(), "app.json"))

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	if err := file.Write(ctx, []byte("previous")); err != nil {
		t.Fatal(err)
	}

	codec := json.New[int]()

	codec.Encode = func(*int) ([]byte, error) {
		cancel()

		return []byte("new"), nil
	}
	if err := ordo.To(file, codec).Save(ctx, new(int)); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}

	data, err := file.Read(t.Context())
	if err != nil || string(data) != "previous" {
		t.Fatal(string(data), err)
	}
}

func BenchmarkReload(b *testing.B) {
	s := ordo.New(ordo.Loader[config]{
		Layers: []ordo.Formatter[config]{ordo.From(ordo.Bytes(`{"Port":80,"Enabled":true}`), json.New[config]())},
		Equal:  func(a, b *config) bool { return a.Port == b.Port && a.Enabled == b.Enabled },
	})
	ctx := b.Context()
	b.ReportAllocs()

	for b.Loop() {
		if err := s.Reload(ctx); err != nil {
			b.Fatal(err)
		}
	}
}
