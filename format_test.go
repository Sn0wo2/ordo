package ordo_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Sn0wo2/ordo/format/cli"
	"github.com/Sn0wo2/ordo/format/dotenv"
	"github.com/Sn0wo2/ordo/format/env"
	"github.com/Sn0wo2/ordo/format/xml"
)

type address struct {
	Host string `xml:"host"`
}
type server struct {
	Port int     `xml:"port,attr"`
	DB   address `xml:"db"`
}

type custom string

func (v *custom) UnmarshalText(b []byte) error {
	if len(b) == 0 {
		return errors.New("empty")
	}

	*v = custom(strings.ToUpper(string(b)))

	return nil
}

type settings struct {
	DB *struct {
		Port uint8 `cli:"listen" env:"LISTEN"`
		Host string
	} `cli:"db" env:"DATABASE"`
	Mode    custom
	Timeout time.Duration
	Enabled bool
	List    []int
	Ignored int `cli:"-" env:"-"`
}

func TestOverrides(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	e := env.New[settings]("APP_")
	e.Strict = true
	e.Values = map[string]string{"APP_MODE": "abc", "APP_TIMEOUT": "2s", "APP_ENABLED": "true", "APP_LIST": "1,2"}

	var c settings
	if _, err := e.Load(ctx, &c); err != nil || c.DB != nil || c.Mode != "ABC" || c.Timeout != 2*time.Second || !c.Enabled || len(c.List) != 2 {
		t.Fatal(c, err)
	}

	e.Values = map[string]string{"APP_DATABASE_LISTEN": "8", "APP_DATABASE_HOST": "localhost"}
	if _, err := e.Load(ctx, &c); err != nil || c.DB == nil || c.DB.Port != 8 {
		t.Fatal(c, err)
	}

	args := cli.New[settings]("app.", "--app.db.listen=0", "--app.db.host=", "--app.mode", "test", "--app.enabled=false", "--app.list=")
	if _, err := args.Load(ctx, &c); err != nil || c.Enabled || c.DB.Port != 0 || c.DB.Host != "" || c.Mode != "TEST" || c.List == nil || len(c.List) != 0 {
		t.Fatal(c, err)
	}

	e.Values = map[string]string{"APP_DATABASE_LISTEN": "secret"}
	if _, err := e.Load(ctx, &c); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatal(err)
	}

	e.Values = map[string]string{"APP_UNKNOWN": "1"}
	if _, err := e.Load(ctx, &c); err == nil {
		t.Fatal("unknown env")
	}

	for _, arg := range []string{"--app.db.listen=256", "--app.timeout", "--app.unknown=1", "--app.mode="} {
		if _, err := cli.New[settings]("app.", arg).Load(ctx, &c); err == nil {
			t.Fatal(arg)
		}
	}
}

func TestDotenv(t *testing.T) {
	t.Parallel()

	codec := dotenv.New[map[string]string](true)
	input := `# first
export A=abc#keep # comment
B="line1
line2\n${A} \"\$" # ignored
C='$A # literal'
D=$A
E=
F="c:\\"
`

	var got map[string]string

	want := map[string]string{"A": "abc#keep", "B": "line1\nline2\nabc#keep \"$", "C": "$A # literal", "D": "abc#keep", "E": "", "F": "c:\\"}
	if err := codec.Decode([]byte(input), &got); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, err)
	}

	for _, bad := range []string{"INVALID", `A="bad`, `A='abc'bad`, "A=a\nA=b", `A=${bad`} {
		if err := codec.Decode([]byte(bad), &got); err == nil {
			t.Fatal(bad)
		}
	}
}

func FuzzDotenv(f *testing.F) {
	for _, s := range []string{"", "a\\", "a\\\"b\n$A", "${A}", "\r\n'#\x00"} {
		f.Add(s)
	}

	codec := dotenv.New[map[string]string](true)

	f.Fuzz(func(t *testing.T, s string) {
		m := map[string]string{"A": s}

		b, err := codec.Encode(&m)
		if err != nil {
			t.Fatal(err)
		}

		var out map[string]string
		if err = codec.Decode(b, &out); err != nil || !reflect.DeepEqual(out, m) {
			t.Fatal(out, err)
		}
	})
}

func BenchmarkEnv(b *testing.B) {
	e := env.New[settings]("APP_")
	e.Values = map[string]string{"APP_ENABLED": "false", "APP_TIMEOUT": "1s"}
	ctx := b.Context()

	var c settings

	b.ReportAllocs()

	for b.Loop() {
		if _, err := e.Load(ctx, &c); err != nil {
			b.Fatal(err)
		}
	}
}

func TestStrictXML(t *testing.T) {
	t.Parallel()

	codec := xml.Strict[server]()
	for _, bad := range []string{`<server extra="0"/>`, `<server/><another/>`, `<server><db unknown="x"/></server>`} {
		if err := codec.Decode([]byte(bad), new(server)); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestDotenvInterpolationLimit(t *testing.T) {
	t.Parallel()

	if _, err := dotenv.Parse([]byte("A=x\n"+strings.Repeat("A=$A$A\n", 24)), false); err == nil {
		t.Fatal("unbounded expansion")
	}
}
