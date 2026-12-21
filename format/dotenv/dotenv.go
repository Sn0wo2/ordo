// Package dotenv parses dotenv documents and maps them to env-tagged structs.
package dotenv

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Sn0wo2/ordo"
	"github.com/Sn0wo2/ordo/internal/fields"
)

func New[T any](strict bool) ordo.Codec[T] {
	schema := fields.Compile[T]("env", "", "_")

	return ordo.Codec[T]{
		Name: "dotenv", Priority: 15, Extensions: []string{".env"},
		Match: func(b []byte) bool {
			for line := range bytes.Lines(b) {
				line = bytes.TrimSpace(line)
				if len(line) == 0 || line[0] == '#' {
					continue
				}

				if bytes.HasPrefix(line, []byte("export ")) || bytes.HasPrefix(line, []byte("export\t")) {
					return true
				}

				key, _, ok := bytes.Cut(line, []byte("="))
				if !ok || len(key) == 0 {
					return false
				}

				for _, c := range key {
					if c != '_' && (c < 'A' || c > 'Z') && (c < '0' || c > '9') {
						return false
					}
				}

				return true
			}

			return false
		},
		Decode: func(data []byte, dst *T) error {
			if dst == nil {
				return errors.New("dotenv: nil destination")
			}

			vars, err := Parse(data, strict)
			if err != nil {
				return err
			}

			if target, ok := any(dst).(*map[string]string); ok {
				if *target == nil {
					*target = vars
				} else {
					maps.Copy(*target, vars)
				}

				return nil
			}

			if strict {
				for name := range vars {
					if _, ok := schema.Names[name]; !ok {
						return fmt.Errorf("dotenv: unknown key %s", name)
					}
				}
			}

			return schema.Decode(dst, func(key string) (string, bool) {
				v, ok := vars[key]

				return v, ok
			})
		},
		Encode: func(src *T) ([]byte, error) {
			if src == nil {
				return nil, errors.New("dotenv: nil value")
			}

			values, ok := any(*src).(map[string]string)
			if !ok {
				var err error

				values, err = schema.Encode(src)
				if err != nil {
					return nil, err
				}
			}

			var b strings.Builder

			for _, key := range slices.Sorted(maps.Keys(values)) {
				if key == "" || key[0] >= '0' && key[0] <= '9' || strings.IndexFunc(key, func(c rune) bool {
					return c != '_' && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9')
				}) >= 0 {
					return nil, errors.New("dotenv: invalid key")
				}

				b.WriteString(key)
				b.WriteString("=\"")

				for _, ch := range []byte(values[key]) {
					switch ch {
					case '\\', '"', '$':
						b.WriteByte('\\')
						b.WriteByte(ch)
					case '\r':
						b.WriteString(`\r`)
					case '\n':
						b.WriteString(`\n`)
					case '\t':
						b.WriteString(`\t`)
					default:
						b.WriteByte(ch)
					}
				}

				b.WriteString("\"\n")
			}

			return []byte(b.String()), nil
		},
	}
}

func Parse(data []byte, strict bool) (map[string]string, error) {
	identifier := func(text string) int {
		const letters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ_"
		for i := range len(text) {
			if strings.IndexByte(letters, text[i]) < 0 && (i == 0 || strings.IndexByte("0123456789", text[i]) < 0) {
				return i
			}
		}

		return len(text)
	}
	text := strings.ReplaceAll(strings.TrimPrefix(string(data), "\ufeff"), "\r\n", "\n")
	vars := make(map[string]string)
	remaining := 8 << 20

	for len(text) > 0 {
		text = strings.TrimLeft(text, " \t\r\n")
		if text == "" {
			break
		}

		if text[0] == '#' {
			_, text, _ = strings.Cut(text, "\n")

			continue
		}

		if strings.HasPrefix(text, "export") && len(text) > 6 && strings.IndexByte(" \t", text[6]) >= 0 {
			text = strings.TrimLeft(text[6:], " \t")
		}

		pos := strings.IndexAny(text, "=\n")
		if pos < 0 || text[pos] != '=' {
			return nil, errors.New("dotenv: expected assignment")
		}

		key := strings.TrimRight(text[:pos], " \t")
		if key == "" || identifier(key) != len(key) {
			return nil, errors.New("dotenv: invalid key")
		}

		text = strings.TrimLeft(text[pos+1:], " \t")

		var quote byte
		if len(text) > 0 && (text[0] == '\'' || text[0] == '"') {
			quote = text[0]
			text = text[1:]
		}

		var out strings.Builder

		closed := quote == 0

		for len(text) > 0 {
			ch := text[0]
			if quote != 0 && ch == quote {
				text = text[1:]
				closed = true

				break
			}

			if quote == 0 && (ch == '\n' || ch == '#' && (out.Len() == 0 || strings.IndexByte(" \t", out.String()[out.Len()-1]) >= 0)) {
				break
			}

			text = text[1:]
			if ch == '\\' && len(text) > 0 {
				next := text[0]
				if next == quote || next == '\\' || quote != '\'' && strings.IndexByte(`$#"`, next) >= 0 {
					out.WriteByte(next)

					text = text[1:]

					continue
				}

				if quote == '"' {
					if i := strings.IndexByte("nrt", next); i >= 0 {
						out.WriteByte("\n\r\t"[i])

						text = text[1:]

						continue
					}
				}
			}

			if ch == '$' && quote != '\'' {
				var name string

				if strings.HasPrefix(text, "{") {
					var ok bool

					name, text, ok = strings.Cut(text[1:], "}")
					if !ok || name == "" || identifier(name) != len(name) {
						return nil, fmt.Errorf("dotenv: bad interpolation in %s", key)
					}
				} else {
					n := identifier(text)
					if n == 0 {
						out.WriteByte(ch)

						continue
					}

					name, text = text[:n], text[n:]
				}

				if len(vars[name]) > remaining {
					return nil, errors.New("dotenv: interpolation limit exceeded")
				}

				remaining -= len(vars[name])
				out.WriteString(vars[name])

				continue
			}

			out.WriteByte(ch)
		}

		if !closed {
			return nil, fmt.Errorf("dotenv: unterminated value for %s", key)
		}

		tail, rest, _ := strings.Cut(text, "\n")
		if tail = strings.TrimSpace(tail); tail != "" && tail[0] != '#' {
			return nil, fmt.Errorf("dotenv: trailing data for %s", key)
		}

		text = rest

		value := out.String()
		if quote == 0 {
			value = strings.TrimRight(value, " \t")
		}

		if _, exists := vars[key]; strict && exists {
			return nil, fmt.Errorf("dotenv: duplicate key %s", key)
		}

		vars[key] = value
	}

	return vars, nil
}
