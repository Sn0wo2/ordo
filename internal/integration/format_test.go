package integration_test

import (
	"reflect"
	"testing"

	"github.com/Sn0wo2/ordo"
	"github.com/Sn0wo2/ordo/format/dotenv"
	"github.com/Sn0wo2/ordo/format/ini"
	"github.com/Sn0wo2/ordo/format/json"
	"github.com/Sn0wo2/ordo/format/toml"
	"github.com/Sn0wo2/ordo/format/xml"
	"github.com/Sn0wo2/ordo/format/yaml"
)

type address struct {
	Host string `ini:"host" json:"host" toml:"host" xml:"host" yaml:"host"`
}
type server struct {
	Port int     `ini:"port" json:"port" toml:"port" xml:"port,attr" yaml:"port"`
	DB   address `ini:"db"   json:"db"   toml:"db"   xml:"db"        yaml:"db"`
}

func TestStrict(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		c         ordo.Codec[server]
		good, bad string
	}{
		{json.Strict[server](), `{"port":0}`, `{"db":{"extra":1}}`},
		{yaml.Strict[server](), "port: 0", "db:\n  extra: 1\n"},
		{toml.Strict[server](), "port = 0", "[db]\nextra = 1"},
		{xml.Strict[server](), `<server port="0"/>`, `<server><db><extra/></db></server>`},
		{ini.Strict[server](), "port=0", "[db]\nextra=1"},
		{dotenv.New[server](true), "PORT=0", "DB_EXTRA=1"},
	} {
		t.Run(tc.c.Name, func(t *testing.T) {
			t.Parallel()

			initial := server{Port: 8, DB: address{Host: "test"}}

			data, err := tc.c.Encode(&initial)
			if err != nil {
				t.Fatal(err)
			}

			var got server
			if err = tc.c.Decode(data, &got); err != nil || got != initial {
				t.Fatal(string(data), got, err)
			}

			if err = tc.c.Decode([]byte(tc.good), &got); err != nil || got.Port != 0 || got.DB != initial.DB {
				t.Fatal(got, err)
			}

			if err = tc.c.Decode([]byte(tc.bad), &got); err == nil {
				t.Fatal("accepted unknown field")
			}
		})
	}
}

func TestNativeCollections(t *testing.T) {
	t.Parallel()

	type lists struct {
		Values []int          `json:"values" toml:"values" xml:"value" yaml:"values"`
		Labels map[string]int `json:"labels" toml:"labels" xml:"-"     yaml:"labels"`
	}
	for _, tc := range []struct {
		codec ordo.Codec[lists]
		data  string
		want  []int
	}{
		{json.New[lists](), `{"values":[],"labels":null}`, []int{}},
		{yaml.New[lists](), "values: []\nlabels: null\n", []int{}},
		{toml.New[lists](), "values=[]\n", []int{}},
		{xml.New[lists](), "<lists><value>2</value></lists>", []int{1, 2}},
	} {
		v := lists{Values: []int{1}, Labels: map[string]int{"a": 1}}
		if err := tc.codec.Decode([]byte(tc.data), &v); err != nil || !reflect.DeepEqual(v.Values, tc.want) {
			t.Fatal(tc.codec.Name, v, err)
		}

		switch tc.codec.Name {
		case "json", "yaml":
			if v.Labels != nil {
				t.Fatal(tc.codec.Name, v)
			}
		default:
			if v.Labels["a"] != 1 {
				t.Fatal(tc.codec.Name, v)
			}
		}
	}
}

func TestProbe(t *testing.T) {
	t.Parallel()

	codecs := []ordo.Codec[server]{
		yaml.Strict[server](), toml.Strict[server](), ini.Strict[server](), dotenv.New[server](true), xml.Strict[server](), json.Strict[server](),
	}

	for format, document := range map[string]string{
		"json":   `{"port":8}`,
		"xml":    `<server port="8"/>`,
		"ini":    "[db]\nhost=example",
		"dotenv": "# comment\nPORT=8",
		"toml":   "[db]\nhost=\"example\"",
		"yaml":   "db:\n  host: key=value",
	} {
		var v server

		origin, err := ordo.From(ordo.Bytes(document), codecs...).Load(t.Context(), &v)
		if err != nil || origin.Format != format {
			t.Errorf("%s: %v %v", format, origin, err)
		}
	}
}
