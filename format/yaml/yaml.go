// Package yaml provides YAML codecs using go.yaml.in/yaml/v4.
package yaml

import (
	"github.com/Sn0wo2/ordo"
	"go.yaml.in/yaml/v4"
)

func New[T any](opts ...yaml.Option) ordo.Codec[T] {
	return ordo.Codec[T]{
		Name: "yaml", Extensions: []string{".yaml", ".yml"}, Priority: 50,
		Match:  func(b []byte) bool { return len(b) > 0 },
		Decode: func(b []byte, v *T) error { return yaml.Load(b, v, opts...) },
		Encode: func(v *T) ([]byte, error) { return yaml.Dump(v, opts...) },
	}
}
func Strict[T any]() ordo.Codec[T] { return New[T](yaml.WithKnownFields()) }
