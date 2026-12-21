# ordo

[![CI](https://github.com/Sn0wo2/ordo/actions/workflows/ci.yml/badge.svg)](https://github.com/Sn0wo2/ordo/actions/workflows/ci.yml) [![CodeQL](https://github.com/Sn0wo2/ordo/actions/workflows/codeql.yml/badge.svg)](https://github.com/Sn0wo2/ordo/actions/workflows/codeql.yml) [![Release](https://github.com/Sn0wo2/ordo/actions/workflows/release.yml/badge.svg)](https://github.com/Sn0wo2/ordo/actions/workflows/release.yml) [![Ask DeepWiki](https://deepwiki.com/badge.svg)](https://deepwiki.com/Sn0wo2/ordo)

> Load typed configuration from files, environment variables and command-line flags.

English | [简体中文](README.zh-CN.md)

## Quick start

```go
package main

import (
    "context"
    "errors"
    "fmt"
    "os"

    "github.com/Sn0wo2/ordo"
    "github.com/Sn0wo2/ordo/format/cli"
    "github.com/Sn0wo2/ordo/format/env"
    "github.com/Sn0wo2/ordo/format/json"
)

type Config struct {
    Port int `json:"port" env:"PORT" cli:"port"`
}

func main() {
    loader := ordo.Loader[Config]{
        Defaults: func() Config { return Config{Port: 8080} },
        Layers: []ordo.Formatter[Config]{
            ordo.Optional(ordo.From(ordo.File("app.json"), json.Strict[Config]())),
            env.New[Config]("APP_"),
            cli.New[Config]("", os.Args[1:]...),
        },
        Validate: func(_ context.Context, c *Config) error {
            if c.Port < 0 || c.Port > 65535 {
                return errors.New("port out of range")
            }
            return nil
        },
    }

    snapshot, err := loader.Load(context.Background())
    if err != nil {
        panic(err)
    }

    fmt.Println(snapshot.Value.Port)
}
```

`APP_PORT=9000` overrides `app.json`, and `--port=0` overrides both. A zero `Loader[T]` loads the zero value of `T`.

## Loading

1. `Defaults` creates a fresh candidate value.
2. Layers load in declaration order, or `Loader.Merge` takes over each layer when set.
3. `Migrate`, `Transform` and `Validate` run in order.
4. Any error discards the candidate and publishes nothing.

`Snapshot.Origins` lists each layer's input name, format and skip status in order; field-level writes are not tracked. A formatter implements `Load(context.Context, *T) (Origin, error)` and may implement `Watcher`; `Saver` is separate. `Optional` skips missing inputs (`fs.ErrNotExist`, including HTTP 404) while permission, decode and combined errors still fail the load. Custom formatters must report a missing input before touching `dst`.

## Formats

The root package uses only the standard library; each format is a separate package.

| Package | Constructors | Overlay behavior |
| --- | --- | --- |
| `json` | `New[T](opts...)`, `Strict[T]()` | `encoding/json/v2`. Missing fields survive; `null` clears, `[]` replaces slices, `{}` merges maps. Field names are case-sensitive by default. |
| `xml` | `New[T]()`, `Strict[T]()` | `encoding/xml` appends repeated elements to slices and leaves missing elements untouched, with no implicit null. Strict rejects unknown elements, attributes and trailing content, except under custom unmarshallers. |
| `yaml` | `New[T](opts...)`, `Strict[T]()` | `go.yaml.in/yaml/v4`, one document by default. Sequences replace slices, null clears nullable fields. Strict enables known fields. |
| `toml` | `New[T]()`, `Strict[T]()` | `go-toml/v2`. Tables decode into the candidate, arrays replace slices, and TOML has no null. |
| `ini` | `New[T]()`, `Strict[T]()` | `gopkg.in/ini.v1` with conversion errors on. Strict checks section names and rejects `extends`/`nonunique`. Empty strings and lists follow the INI mapper. |
| `dotenv` | `New[T](strict)` | `env` tags; a `map[string]string` gets literal keys. Strict rejects duplicates and unknown keys. |
| `env` | `New[T](prefix)` | Reads the environment on every load; set `Values` for isolated input. `Strict` rejects unknown keys under the prefix. |
| `cli` | `New[T](prefix, args...)` | Parses the given arguments once; only present flags apply and the last occurrence wins. |
| `value` | `Value[T](func() T)` | Replaces the whole candidate, zeros included. Return fresh mutable state. |
| `fn` | `Func[T](func(context.Context, *T) error)` | Applies a typed patch in place. |

`dotenv.Parse(data, strict)` reads assignments without modifying the process environment.

Decoders write into the candidate directly, so no universal rule covers null, empty collections or map replacement. Use pointers or custom unmarshalling when a distinction must survive; JSON `null` and an absent pointer both leave `nil` on a zero candidate.

### Merge policy

Override `Loader.Merge` to control how a layer combines with the candidate. This policy appends `Hosts` and overlays everything else:

```go
loader.Merge = func(ctx context.Context, dst *Config, f ordo.Formatter[Config]) (ordo.Origin, error) {
    previous := dst.Hosts
    dst.Hosts = nil

    origin, err := f.Load(ctx, dst)
    if err == nil {
        dst.Hosts = append(previous, dst.Hosts...)
    }

    return origin, err
}
```

### Names and values

`DB.Host` becomes `DB_HOST` for `env` and `dotenv`, or `db.host` for `cli`. Prefixes are literal, so `env.New[Config]("APP_")` with `env:"DATABASE"` on the parent and `env:"ADDR"` on the child produces `APP_DATABASE_ADDR`. Anonymous structs flatten, `"-"` skips a field, and duplicate or recursive names are rejected.

Scalars accept width-checked integers, floats, booleans, strings, `time.Duration` and `encoding.TextUnmarshaler`; slices use commas. An empty string clears a string or yields an empty slice, while an empty number is an error. CLI takes `-name=value`, `--name value`, `--enabled` and `--enabled=false`; use `=` for values beginning with `--`, and a standalone `--` ends parsing.

## Inputs and outputs

```go
j, y := json.Strict[Config](), yaml.Strict[Config]()

file, err := ordo.Search(ctx, []string{"./app", "/etc/myapp/app"}, j, y)
if err != nil {
    return err
}

loader := ordo.Loader[Config]{
    Layers: []ordo.Formatter[Config]{ordo.From(file, j, y)},
}

snap, err := loader.Load(ctx)
if err != nil {
    return err
}

return ordo.To(ordo.File("export.yaml"), y).Save(ctx, &snap.Value)
```

`Search` tries each exact path, then its extensions, before the next path. With one codec it always wins. With several, `From` matches extensions case-insensitively, then `Match` on trimmed content, breaking ties by `Priority` and declaration order. The decoder runs once, and a decode error stops the load. Specify one codec or an extension when TOML, INI, dotenv or YAML could match the same input.

| I/O | Behavior |
| --- | --- |
| `ordo.File(path)` | Read, watch, save. Saves write a synced temp file in the same directory and rename it, keeping permission bits where supported and using `0600` for new files; symlinks are rejected and atomicity depends on OS rename. |
| `ordo.FS{FS: files, Path: "app.json"}` | Read any `fs.FS`, including `embed.FS`. |
| `ordo.Bytes(data)` | Borrows immutable bytes. |
| `ordo.Reader(r)` | Caches the first read for replay; the caller closes `r`. |
| `ordo.Writer(w)` | Checks short writes; the caller flushes and closes `w`. |
| `httpio.HTTP{URL: endpoint, Client: client}` | GET reads up to `MaxBytes` (8 MiB by default), PUT saves. Set client or context timeouts; origin names omit credentials, path and query. |

Cancellation is checked between stages and before the file rename. HTTP requests use the caller's context; blocking readers, writers, filesystem calls and native codecs cannot be interrupted by context alone.

## Watching

```go
loader.OnChange = func(ctx context.Context, event ordo.Event[Config]) {
    if event.Err != nil {
        return
    }

    log.Printf("published version %d", event.After.Version)
}

store := ordo.New(loader)

watch, err := store.Watch(ctx)
if err != nil {
    return err
}
defer watch.Close()
```

- `New` clones the layers; keep formatters, borrowed data and callbacks stable afterwards.
- `Reload` serializes writers. `Snapshot` is one atomic load and is nil before the first success. `Store.Save` reads one snapshot; the caller picks the destination.
- Published values, maps, pointers, slices and origins are read-only. Factories return independent data, and hooks must not retain candidates.
- `Watch` subscribes before its initial reload, needs a watchable layer, and closes acquired handles in reverse on failure. One subscription per store coalesces notifications.
- `File` polls identity, size, mode and modification time every 250 ms; edits between polls can be missed. Use `Reload` or a custom `Watcher` for the rest.
- Unchanged values keep their snapshot and version; `Loader.Equal` can replace `reflect.DeepEqual`.
- Errors keep the previous snapshot and notify `OnChange` with `Err`. Callbacks run synchronously, so avoid `Reload`, `Watch` and `Close` inside them.
- Bind a watch to the owning context or close it to wait for cleanup. Stores never close application-owned resources.

## Errors

`LoadError` reports the stage and origin without decoder input; inspect causes with `errors.Is` and `errors.As`. Native errors can carry secrets, so avoid logging raw causes, snapshots, arguments or encoded data. Saving writes the full effective configuration, including environment and CLI overrides.
