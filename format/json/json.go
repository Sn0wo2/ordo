// Package json provides JSON codecs using encoding/json/v2.
package json

import (
	"bytes"
	"encoding/json/v2"
	"strings"

	"github.com/Sn0wo2/ordo"
)

func New[T any](opts ...json.Options) ordo.Codec[T] {
	options := json.JoinOptions(opts...)

	return ordo.Codec[T]{
		Name: "json", Extensions: []string{".json"}, Priority: 10,
		Match: func(b []byte) bool {
			if len(b) == 0 {
				return false
			}

			if b[0] != '[' {
				return b[0] == '{' || b[0] == '"' || bytes.Equal(b, []byte("null"))
			}

			rest := bytes.TrimSpace(b[1:])
			if len(rest) > 1 && rest[0] == '[' && strings.IndexByte("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ_", rest[1]) >= 0 {
				return false
			}

			return len(rest) == 0 || strings.IndexByte(`{["]-0123456789`, rest[0]) >= 0 || bytes.HasPrefix(rest, []byte("true")) || bytes.HasPrefix(rest, []byte("false")) || bytes.HasPrefix(rest, []byte("null"))
		},
		Decode: func(b []byte, v *T) error { return json.Unmarshal(b, v, options) },
		Encode: func(v *T) ([]byte, error) { return json.Marshal(v, options) },
	}
}
func Strict[T any]() ordo.Codec[T] { return New[T](json.RejectUnknownMembers(true)) }
