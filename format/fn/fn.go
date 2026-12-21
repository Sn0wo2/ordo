// Package fn adapts a typed function into a formatter.
package fn

import (
	"context"
	"errors"

	"github.com/Sn0wo2/ordo"
)

type Func[T any] func(context.Context, *T) error

func (f Func[T]) Load(ctx context.Context, dst *T) (ordo.Origin, error) {
	o := ordo.Origin{Name: "function", Format: "func"}
	if err := ctx.Err(); err != nil {
		return o, err
	}

	if f == nil || dst == nil {
		return o, errors.New("ordo: nil function or destination")
	}

	return o, f(ctx, dst)
}
