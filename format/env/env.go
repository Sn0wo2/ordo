// Package env maps environment variables to fields of a struct.
package env

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/Sn0wo2/ordo"
	"github.com/Sn0wo2/ordo/internal/fields"
)

type Formatter[T any] struct {
	schema fields.Schema
	prefix string
	Values map[string]string
	Strict bool
}

func New[T any](prefix string) Formatter[T] {
	return Formatter[T]{schema: fields.Compile[T]("env", prefix, "_"), prefix: prefix}
}

func (f Formatter[T]) Load(ctx context.Context, dst *T) (ordo.Origin, error) {
	o := ordo.Origin{Name: "environment", Format: "env"}
	if err := ctx.Err(); err != nil {
		return o, err
	}

	values := f.Values
	if f.Strict {
		if values == nil {
			values = make(map[string]string)

			for _, pair := range os.Environ() {
				key, val, _ := strings.Cut(pair, "=")
				if strings.HasPrefix(key, f.prefix) {
					values[key] = val
				}
			}
		}

		for key := range values {
			if _, ok := f.schema.Names[key]; !ok && strings.HasPrefix(key, f.prefix) {
				return o, fmt.Errorf("env: unknown key %s", key)
			}
		}
	}

	lookup := os.LookupEnv
	if values != nil {
		lookup = func(k string) (string, bool) {
			v, ok := values[k]

			return v, ok
		}
	}

	return o, f.schema.Decode(dst, lookup)
}
