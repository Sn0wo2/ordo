// Package ini provides INI codecs backed by gopkg.in/ini.v1.
package ini

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/Sn0wo2/ordo"
	"gopkg.in/ini.v1"
)

func New[T any]() ordo.Codec[T] {
	return ordo.Codec[T]{
		Name: "ini", Extensions: []string{".ini"}, Priority: 30,
		Match: func(b []byte) bool {
			for line := range bytes.Lines(b) {
				line = bytes.TrimSpace(line)
				if len(line) == 0 || line[0] == '#' {
					continue
				}

				if line[0] == '[' || line[0] == ';' {
					return true
				}

				key, _, ok := bytes.Cut(line, []byte("="))

				return ok && bytes.IndexByte(key, ':') < 0
			}

			return false
		},
		Decode: func(b []byte, v *T) error { return ini.StrictMapTo(v, b) },
		Encode: func(v *T) ([]byte, error) {
			f := ini.Empty()
			if err := f.ReflectFrom(v); err != nil {
				return nil, err
			}

			var data bytes.Buffer

			_, err := f.WriteTo(&data)

			return data.Bytes(), err
		},
	}
}

func Strict[T any]() ordo.Codec[T] {
	c := New[T]()
	keys := make(map[string]map[string]bool)

	var visit func(string, reflect.Type) error

	visit = func(section string, t reflect.Type) error {
		keys[section] = map[string]bool{}

		for field := range t.Fields() {
			if !field.IsExported() {
				continue
			}

			name, opts, _ := strings.Cut(field.Tag.Get("ini"), ",")
			if name == "-" {
				continue
			}

			if name == "" {
				name = field.Name
			}

			typ := field.Type
			if typ.Kind() == reflect.Pointer {
				typ = typ.Elem()
			}

			if strings.Contains(opts, "extends") || strings.Contains(opts, "nonunique") {
				return fmt.Errorf("ini: unsupported strict tag on %s", field.Name)
			}

			if typ.Kind() == reflect.Struct && typ != reflect.TypeFor[time.Time]() {
				if _, ok := keys[name]; ok {
					return fmt.Errorf("ini: repeated section %s", name)
				}

				if err := visit(name, typ); err != nil {
					return err
				}
			} else {
				keys[section][name] = true
			}
		}

		return nil
	}
	root := reflect.TypeFor[T]()

	var schemaErr error
	if root.Kind() != reflect.Struct {
		schemaErr = errors.New("ini: expected a struct")
	} else {
		schemaErr = visit(ini.DefaultSection, root)
	}

	c.Decode = func(b []byte, v *T) error {
		if schemaErr != nil {
			return schemaErr
		}

		f, err := ini.Load(b)
		if err != nil {
			return err
		}

		for _, sec := range f.Sections() {
			allowed, ok := keys[sec.Name()]
			if !ok {
				return fmt.Errorf("ini: unknown section %s", sec.Name())
			}

			for _, key := range sec.Keys() {
				if !allowed[key.Name()] {
					return fmt.Errorf("ini: unknown key %s", key.Name())
				}
			}
		}

		return f.StrictMapTo(v)
	}

	return c
}
