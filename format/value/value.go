// Package value supplies a configuration value from a factory.
package value

import (
	"context"
	"errors"

	"github.com/Sn0wo2/ordo"
)

type Value[T any] func() T

func (v Value[T]) Load(ctx context.Context, dst *T) (ordo.Origin, error) {
	o := ordo.Origin{Name: "value", Format: "value"}
	if err := ctx.Err(); err != nil {
		return o, err
	}

	if v == nil || dst == nil {
		return o, errors.New("ordo: nil value factory or destination")
	}

	*dst = v()

	return o, nil
}
