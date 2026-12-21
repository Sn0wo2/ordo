// Package cli maps command-line flags to fields of a struct.
package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Sn0wo2/ordo"
	"github.com/Sn0wo2/ordo/internal/fields"
)

type Formatter[T any] struct {
	schema fields.Schema
	values map[string]string
}

func New[T any](prefix string, args ...string) Formatter[T] {
	schema := fields.Compile[T]("cli", prefix, ".")
	if schema.Err != nil {
		return Formatter[T]{schema: schema}
	}

	values := make(map[string]string)

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			break
		}

		if len(arg) < 2 || arg[0] != '-' {
			schema.Err = errors.New("cli: unexpected positional argument")

			break
		}

		key, val, has := strings.Cut(strings.TrimPrefix(arg[1:], "-"), "=")

		field, ok := schema.Names[key]
		if !ok {
			schema.Err = fmt.Errorf("cli: unknown flag %s", key)

			break
		}

		if !has {
			if field.Bool {
				val = "true"
			} else {
				i++
				if i >= len(args) || strings.HasPrefix(args[i], "--") {
					schema.Err = fmt.Errorf("cli: missing value for %s", key)

					break
				}

				val = args[i]
			}
		}

		values[key] = val
	}

	return Formatter[T]{schema: schema, values: values}
}

func (f Formatter[T]) Load(ctx context.Context, dst *T) (ordo.Origin, error) {
	o := ordo.Origin{Name: "arguments", Format: "cli"}
	if err := ctx.Err(); err != nil {
		return o, err
	}

	return o, f.schema.Decode(dst, func(k string) (string, bool) {
		v, ok := f.values[k]

		return v, ok
	})
}
