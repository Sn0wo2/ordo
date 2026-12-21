package fields

import (
	"encoding"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Field struct {
	Name  string
	Index []int
	Bool  bool
}

type Schema struct {
	Fields []Field
	Names  map[string]Field
	Err    error
}

func Compile[T any](tag, prefix, sep string) Schema {
	s := Schema{Names: make(map[string]Field)}
	stack := map[reflect.Type]bool{}

	var visit func(reflect.Type, string, []int) error

	visit = func(t reflect.Type, p string, path []int) error {
		if t.Kind() != reflect.Struct || stack[t] {
			return fmt.Errorf("%s: expected a non-recursive struct at %s", tag, p)
		}

		stack[t] = true
		defer delete(stack, t)

		for f := range t.Fields() {
			if !f.IsExported() {
				continue
			}

			name, _, _ := strings.Cut(f.Tag.Get(tag), ",")
			if name == "-" {
				continue
			}

			typ := f.Type
			for typ.Kind() == reflect.Pointer {
				if typ.Name() != "" {
					return fmt.Errorf("%s: named pointer at %s", tag, f.Name)
				}

				typ = typ.Elem()
			}

			nested := typ.Kind() == reflect.Struct && !reflect.PointerTo(typ).Implements(reflect.TypeFor[encoding.TextUnmarshaler]())
			if name == "" && (!nested || !f.Anonymous) {
				name = strings.ToUpper(f.Name)
				if tag == "cli" {
					name = strings.ToLower(f.Name)
				}
			}

			index := append(slices.Clip(path), f.Index...)

			if nested {
				next := p
				if name != "" {
					next += name + sep
				}

				if err := visit(typ, next, index); err != nil {
					return err
				}

				continue
			}

			name = p + name
			if _, ok := s.Names[name]; ok {
				return fmt.Errorf("%s: duplicate field %s", tag, name)
			}

			field := Field{Name: name, Index: index, Bool: typ.Kind() == reflect.Bool}
			s.Fields = append(s.Fields, field)
			s.Names[name] = field
		}

		return nil
	}
	s.Err = visit(reflect.TypeFor[T](), prefix, nil)

	return s
}

type ParseError struct {
	Name string
	Err  error
}

func (e *ParseError) Error() string { return "invalid value for " + e.Name }
func (e *ParseError) Unwrap() error { return e.Err }

func (s Schema) Decode(dst any, lookup func(string) (string, bool)) error {
	if s.Names == nil {
		return errors.New("uninitialized field schema")
	}

	if s.Err != nil {
		return s.Err
	}

	root := reflect.ValueOf(dst)
	if root.IsNil() {
		return errors.New("nil destination")
	}

	var parse func(reflect.Value, string) error

	parse = func(v reflect.Value, text string) error {
		for v.Kind() == reflect.Pointer {
			if v.IsNil() {
				v.Set(reflect.New(v.Type().Elem()))
			}

			v = v.Elem()
		}

		if u, ok := v.Addr().Interface().(encoding.TextUnmarshaler); ok {
			return u.UnmarshalText([]byte(text))
		}

		if v.Type() == reflect.TypeFor[time.Duration]() {
			n, err := time.ParseDuration(text)
			if err == nil {
				v.SetInt(int64(n))
			}

			return err
		}

		switch kind := v.Kind(); {
		case kind == reflect.String:
			v.SetString(text)
		case kind == reflect.Bool:
			n, err := strconv.ParseBool(text)
			if err != nil {
				return err
			}

			v.SetBool(n)
		case kind >= reflect.Int && kind <= reflect.Int64:
			n, err := strconv.ParseInt(text, 10, v.Type().Bits())
			if err != nil {
				return err
			}

			v.SetInt(n)
		case kind >= reflect.Uint && kind <= reflect.Uintptr:
			n, err := strconv.ParseUint(text, 10, v.Type().Bits())
			if err != nil {
				return err
			}

			v.SetUint(n)
		case kind == reflect.Float32 || kind == reflect.Float64:
			n, err := strconv.ParseFloat(text, v.Type().Bits())
			if err != nil {
				return err
			}

			v.SetFloat(n)
		case kind == reflect.Slice:
			if text == "" {
				v.Set(reflect.MakeSlice(v.Type(), 0, 0))

				return nil
			}

			parts := strings.Split(text, ",")

			values := reflect.MakeSlice(v.Type(), len(parts), len(parts))
			for i, part := range parts {
				if err := parse(values.Index(i), part); err != nil {
					return err
				}
			}

			v.Set(values)
		default:
			return fmt.Errorf("unsupported type %s", v.Type())
		}

		return nil
	}
	for _, field := range s.Fields {
		text, ok := lookup(field.Name)
		if !ok {
			continue
		}

		v := root
		for _, i := range field.Index {
			for v.Kind() == reflect.Pointer {
				if v.IsNil() {
					v.Set(reflect.New(v.Type().Elem()))
				}

				v = v.Elem()
			}

			v = v.Field(i)
		}

		if err := parse(v, text); err != nil {
			return &ParseError{Name: field.Name, Err: err}
		}
	}

	return nil
}

func (schema Schema) Encode(src any) (map[string]string, error) {
	if schema.Err != nil {
		return nil, schema.Err
	}

	values := make(map[string]string, len(schema.Fields))

	var format func(reflect.Value) (string, error)

	format = func(v reflect.Value) (string, error) {
		for v.Kind() == reflect.Pointer {
			if v.IsNil() {
				return "", errors.New("nil list element")
			}

			v = v.Elem()
		}

		if m, ok := v.Addr().Interface().(encoding.TextMarshaler); ok {
			b, err := m.MarshalText()

			return string(b), err
		}

		if v.Type() == reflect.TypeFor[time.Duration]() {
			return time.Duration(v.Int()).String(), nil
		}

		switch kind := v.Kind(); {
		case kind == reflect.String:
			return v.String(), nil
		case kind == reflect.Bool:
			return strconv.FormatBool(v.Bool()), nil
		case kind >= reflect.Int && kind <= reflect.Int64:
			return strconv.FormatInt(v.Int(), 10), nil
		case kind >= reflect.Uint && kind <= reflect.Uintptr:
			return strconv.FormatUint(v.Uint(), 10), nil
		case kind == reflect.Float32 || kind == reflect.Float64:
			return strconv.FormatFloat(v.Float(), 'g', -1, v.Type().Bits()), nil
		case kind == reflect.Slice:
			parts := make([]string, v.Len())
			for i := range parts {
				text, err := format(v.Index(i))
				if err != nil {
					return "", err
				}

				if strings.Contains(text, ",") || text == "" && len(parts) == 1 {
					return "", errors.New("ambiguous list element")
				}

				parts[i] = text
			}

			return strings.Join(parts, ","), nil
		}

		return "", fmt.Errorf("unsupported type %s", v.Type())
	}

fieldsLoop:
	for _, f := range schema.Fields {
		v := reflect.ValueOf(src)
		for _, i := range f.Index {
			for v.Kind() == reflect.Pointer {
				if v.IsNil() {
					continue fieldsLoop
				}

				v = v.Elem()
			}

			v = v.Field(i)
		}

		for v.Kind() == reflect.Pointer {
			if v.IsNil() {
				continue fieldsLoop
			}

			v = v.Elem()
		}

		if v.Kind() == reflect.Slice && v.IsNil() {
			continue
		}

		text, err := format(v)
		if err != nil {
			return nil, err
		}

		values[f.Name] = text
	}

	return values, nil
}
