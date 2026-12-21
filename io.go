package ordo

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type Bytes []byte

func (Bytes) Name() string                               { return "bytes" }
func (b Bytes) Read(ctx context.Context) ([]byte, error) { return b, ctx.Err() }

type FS struct {
	FS   fs.FS
	Path string
}

func (f FS) Name() string { return f.Path }
func (f FS) Read(ctx context.Context) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if f.FS == nil {
		return nil, errors.New("ordo: nil filesystem")
	}

	return fs.ReadFile(f.FS, f.Path)
}

type reader func() ([]byte, error)

func Reader(r io.Reader) Input {
	return reader(sync.OnceValues(func() ([]byte, error) {
		if r == nil {
			return nil, errors.New("ordo: nil reader")
		}

		return io.ReadAll(r)
	}))
}
func (reader) Name() string { return "reader" }
func (r reader) Read(ctx context.Context) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return r()
}

type writer struct{ w io.Writer }

func Writer(w io.Writer) Output { return writer{w} }
func (w writer) Write(ctx context.Context, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	if w.w == nil {
		return errors.New("ordo: nil writer")
	}

	n, err := w.w.Write(data)
	if err == nil && n != len(data) {
		return io.ErrShortWrite
	}

	return err
}

type File string

func (f File) Name() string { return string(f) }
func (f File) Read(ctx context.Context) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return os.ReadFile(string(f))
}

func (f File) Write(ctx context.Context, data []byte) (err error) {
	if err = ctx.Err(); err != nil {
		return err
	}

	path := string(f)
	dir := filepath.Dir(path)
	mode := fs.FileMode(0o600)

	info, err := os.Lstat(path)
	switch {
	case err == nil:
		if !info.Mode().IsRegular() {
			return errors.New("ordo: target is not a regular file")
		}

		mode = info.Mode().Perm()
	case errors.Is(err, fs.ErrNotExist):
		if err = os.MkdirAll(dir, 0o750); err != nil {
			return err
		}
	default:
		return err
	}

	tmp, err := os.CreateTemp(dir, ".ordo-*")
	if err != nil {
		return err
	}

	defer func() {
		if err != nil {
			err = errors.Join(err, os.Remove(tmp.Name()))
		}
	}()

	if _, err = tmp.Write(data); err == nil {
		err = tmp.Chmod(mode)
	}

	if err == nil {
		err = tmp.Sync()
	}

	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}

	if err = ctx.Err(); err != nil {
		return err
	}

	return os.Rename(tmp.Name(), path)
}

func (f File) Watch(ctx context.Context, notify func()) (io.Closer, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if notify == nil {
		return nil, errors.New("ordo: nil notification")
	}

	ctx, cancel := context.WithCancel(ctx)
	w := &subscription{cancel: cancel, done: make(chan struct{})}
	stat := func() (fs.FileInfo, string) {
		info, err := os.Stat(string(f))
		if err != nil {
			return nil, err.Error()
		}

		return info, ""
	}
	last, status := stat()

	go func() {
		defer close(w.done)

		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				info, state := stat()
				if state != status || info != nil && last != nil && (info.Size() != last.Size() || info.Mode() != last.Mode() || !info.ModTime().Equal(last.ModTime()) || !os.SameFile(info, last)) {
					last, status = info, state

					notify()
				}
			}
		}
	}()

	return w, nil
}
