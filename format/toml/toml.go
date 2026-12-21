// Package toml provides TOML codecs using github.com/pelletier/go-toml/v2.
package toml

import (
	"bytes"
	"strings"

	"github.com/Sn0wo2/ordo"
	"github.com/pelletier/go-toml/v2"
)

func New[T any]() ordo.Codec[T] {
	return ordo.Codec[T]{
		Name: "toml", Extensions: []string{".toml"}, Priority: 20,
		Match: func(b []byte) bool {
			for line := range bytes.Lines(b) {
				line = bytes.TrimSpace(line)
				if len(line) == 0 || line[0] == '#' {
					continue
				}

				if line[0] == '[' {
					continue
				}

				key, value, ok := bytes.Cut(line, []byte("="))
				if !ok || bytes.IndexByte(key, ':') >= 0 {
					return false
				}

				value = bytes.TrimSpace(value)

				return len(value) > 0 && (strings.IndexByte(`"'[{+-0123456789`, value[0]) >= 0 || bytes.HasPrefix(value, []byte("true")) || bytes.HasPrefix(value, []byte("false")) || bytes.Equal(value, []byte("inf")) || bytes.Equal(value, []byte("nan")))
			}

			return len(b) > 0 && b[0] == '['
		},
		Decode: func(b []byte, v *T) error { return toml.Unmarshal(b, v) },
		Encode: func(v *T) ([]byte, error) { return toml.Marshal(v) },
	}
}

func Strict[T any]() ordo.Codec[T] {
	c := New[T]()
	c.Decode = func(b []byte, v *T) error {
		return toml.NewDecoder(bytes.NewReader(b)).DisallowUnknownFields().Decode(v)
	}

	return c
}
