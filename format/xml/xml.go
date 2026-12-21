// Package xml provides XML codecs using encoding/xml.
package xml

import (
	"bytes"
	"encoding"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"

	"github.com/Sn0wo2/ordo"
)

func New[T any]() ordo.Codec[T] {
	return ordo.Codec[T]{
		Name: "xml", Extensions: []string{".xml"}, Priority: 10,
		Match:  func(b []byte) bool { return len(b) > 0 && b[0] == '<' },
		Decode: func(b []byte, v *T) error { return xml.Unmarshal(b, v) },
		Encode: func(v *T) ([]byte, error) { return xml.Marshal(v) },
	}
}

type node struct {
	elements, attrs     map[xml.Name]*node
	anyElement, anyAttr bool
}

type strictReader struct {
	decoder *xml.Decoder
	root    *node
	stack   []*node
}

func (r *strictReader) Token() (xml.Token, error) {
	tok, err := r.decoder.Token()
	if err != nil {
		return nil, err
	}

	switch x := tok.(type) {
	case xml.StartElement:
		next := r.root

		if len(r.stack) > 0 {
			p := r.stack[len(r.stack)-1]

			next = nil
			if p != nil {
				next = p.elements[x.Name]
				if next == nil {
					next = p.elements[xml.Name{Local: x.Name.Local}]
				}

				if next == nil && !p.anyElement {
					return nil, fmt.Errorf("xml: unknown element %s", x.Name.Local)
				}
			}
		}

		if next != nil && !next.anyAttr {
			for _, attr := range x.Attr {
				if attr.Name.Space == "xmlns" || attr.Name.Local == "xmlns" {
					continue
				}

				_, exact := next.attrs[attr.Name]

				_, plain := next.attrs[xml.Name{Local: attr.Name.Local}]
				if !exact && !plain {
					return nil, fmt.Errorf("xml: unknown attribute %s", attr.Name.Local)
				}
			}
		}

		r.stack = append(r.stack, next)
	case xml.EndElement:
		if len(r.stack) > 0 {
			r.stack = r.stack[:len(r.stack)-1]
		}
	}

	return tok, nil
}

func Strict[T any]() ordo.Codec[T] {
	cache := make(map[reflect.Type]*node)

	var schema func(reflect.Type) *node

	schema = func(t reflect.Type) *node {
		for depth := 0; t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice && t.Elem().Kind() != reflect.Uint8; depth++ {
			if depth >= 64 {
				return &node{}
			}

			t = t.Elem()
		}

		if n := cache[t]; n != nil {
			return n
		}

		n := &node{}

		cache[t] = n
		if reflect.PointerTo(t).Implements(reflect.TypeFor[xml.Unmarshaler]()) {
			n.anyElement = true
			n.anyAttr = true

			return n
		}

		if t.Kind() != reflect.Struct || reflect.PointerTo(t).Implements(reflect.TypeFor[encoding.TextUnmarshaler]()) {
			return n
		}

		n.elements = make(map[xml.Name]*node)
		n.attrs = make(map[xml.Name]*node)

		for _, f := range reflect.VisibleFields(t) {
			if !f.IsExported() || f.Name == "XMLName" {
				continue
			}

			tag, opts, _ := strings.Cut(f.Tag.Get("xml"), ",")
			if tag == "-" || f.Anonymous && tag == "" {
				continue
			}

			if strings.Contains(opts, "any") {
				if strings.Contains(opts, "attr") {
					n.anyAttr = true
				} else {
					n.anyElement = true
				}

				continue
			}

			if strings.Contains(opts, "chardata") || strings.Contains(opts, "cdata") || strings.Contains(opts, "comment") || strings.Contains(opts, "innerxml") {
				continue
			}

			ns, local, ok := strings.Cut(tag, " ")
			if !ok {
				local = tag
				ns = ""
			}

			if local == "" {
				local = f.Name

				ft := f.Type
				for depth := 0; depth < 64 && (ft.Kind() == reflect.Pointer || ft.Kind() == reflect.Slice); depth++ {
					ft = ft.Elem()
				}

				if ft.Kind() == reflect.Struct {
					if field, ok := ft.FieldByName("XMLName"); ok {
						if name := field.Tag.Get("xml"); name != "" {
							if space, part, ok := strings.Cut(name, " "); ok {
								ns, local = space, part
							} else {
								local = name
							}
						}
					}
				}
			}

			if strings.Contains(opts, "attr") {
				n.attrs[xml.Name{Space: ns, Local: local}] = nil

				continue
			}

			parent := n

			for {
				part, rest, more := strings.Cut(local, ">")
				if part == "" {
					part = f.Name
				}

				key := xml.Name{Space: ns, Local: part}
				if !more {
					parent.elements[key] = schema(f.Type)

					break
				}

				if parent.elements[key] == nil {
					parent.elements[key] = &node{elements: make(map[xml.Name]*node)}
				}

				parent = parent.elements[key]
				if parent.elements == nil {
					parent.elements = make(map[xml.Name]*node)
				}

				local = rest
			}
		}

		return n
	}
	root := schema(reflect.TypeFor[T]())
	c := New[T]()
	c.Decode = func(b []byte, v *T) error {
		d := xml.NewDecoder(bytes.NewReader(b))

		stream := &strictReader{decoder: d, root: root}
		if err := xml.NewTokenDecoder(stream).Decode(v); err != nil {
			return err
		}

		for {
			tok, err := d.Token()
			if errors.Is(err, io.EOF) {
				return nil
			}

			if err != nil {
				return err
			}

			switch x := tok.(type) {
			case xml.Comment, xml.ProcInst:
				continue
			case xml.CharData:
				if len(bytes.TrimSpace(x)) == 0 {
					continue
				}
			}

			return errors.New("xml: trailing data")
		}
	}

	return c
}
