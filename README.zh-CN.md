# ordo

[![CI](https://github.com/Sn0wo2/ordo/actions/workflows/ci.yml/badge.svg)](https://github.com/Sn0wo2/ordo/actions/workflows/ci.yml) [![CodeQL](https://github.com/Sn0wo2/ordo/actions/workflows/codeql.yml/badge.svg)](https://github.com/Sn0wo2/ordo/actions/workflows/codeql.yml) [![Release](https://github.com/Sn0wo2/ordo/actions/workflows/release.yml/badge.svg)](https://github.com/Sn0wo2/ordo/actions/workflows/release.yml) [![Ask DeepWiki](https://deepwiki.com/badge.svg)](https://deepwiki.com/Sn0wo2/ordo)

> 从文件, 环境变量和命令行标志加载类型化配置

[English](README.md) | 简体中文

## 快速开始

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

`APP_PORT=9000` 覆盖 `app.json`, `--port=0` 又覆盖两者. `Loader[T]` 的零值加载 `T` 的零值.

## 加载过程

1. `Defaults` 生成全新的候选值.
2. 各层按声明顺序加载; 设置了 `Loader.Merge` 时由它接管每一层.
3. 依次执行 `Migrate`, `Transform` 和 `Validate`.
4. 任何错误都会丢弃候选值, 不发布任何内容.

`Snapshot.Origins` 按顺序列出每层的输入名, 格式和跳过状态; 字段级写入不记录. 格式化器实现 `Load(context.Context, *T) (Origin, error)`, 也可以实现 `Watcher`; `Saver` 独立. `Optional` 会跳过缺失输入 (`fs.ErrNotExist`, 包括 HTTP 404), 权限错误, 解码错误和组合错误仍然让加载失败. 自定义格式化器必须在改动 `dst` 之前报告输入缺失.

## 格式

根包只依赖标准库; 每种格式都是独立包.

| 包 | 构造 | 叠加行为 |
| --- | --- | --- |
| `json` | `New[T](opts...)`, `Strict[T]()` | `encoding/json/v2`. 缺失字段保留; `null` 清空, `[]` 替换切片, `{}` 合并映射. 默认区分字段名大小写. |
| `xml` | `New[T]()`, `Strict[T]()` | `encoding/xml` 把重复元素追加到切片, 缺失元素不改动字段, 没有隐式 null. Strict 拒绝未知元素, 属性和尾部内容, 自定义 unmarshaller 除外. |
| `yaml` | `New[T](opts...)`, `Strict[T]()` | `go.yaml.in/yaml/v4`, 默认只加载一个文档. 序列替换切片, null 清空可空字段. Strict 开启已知字段. |
| `toml` | `New[T]()`, `Strict[T]()` | `go-toml/v2`. 表解码进候选值, 数组替换切片, TOML 没有 null. |
| `ini` | `New[T]()`, `Strict[T]()` | `gopkg.in/ini.v1`, 开启转换错误. Strict 检查节名并拒绝 `extends` / `nonunique`. 空字符串和列表遵循 INI mapper. |
| `dotenv` | `New[T](strict)` | 使用 `env` 标签; `map[string]string` 收到原样键名. Strict 拒绝重复键和未知键. |
| `env` | `New[T](prefix)` | 每次加载都读取环境变量; 设置 `Values` 可隔离输入. `Strict` 拒绝前缀下的未知键. |
| `cli` | `New[T](prefix, args...)` | 只解析给定参数一次; 只有出现的标志生效, 后出现者覆盖前者. |
| `value` | `Value[T](func() T)` | 替换整个候选值, 包括零值. 工厂需返回全新状态. |
| `fn` | `Func[T](func(context.Context, *T) error)` | 原地应用类型化补丁. |

`dotenv.Parse(data, strict)` 只解析赋值, 不修改进程环境.

解码器直接写入候选值, 所以 null, 空集合和映射替换没有统一规则. 需要保留差异时请使用指针或自定义解码; JSON `null` 与缺失指针在零值候选上都会留下 `nil`.

### 合并策略

覆盖 `Loader.Merge` 可以控制每层如何与候选值合并. 下面的策略追加 `Hosts`, 其余字段正常叠加:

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

### 名称与值

`DB.Host` 在 `env` 和 `dotenv` 中变为 `DB_HOST`, 在 `cli` 中为 `db.host`. 前缀按字面拼接, 所以在 `env.New[Config]("APP_")` 下, 父字段标 `env:"DATABASE"`, 子字段标 `env:"ADDR"`, 即得 `APP_DATABASE_ADDR`. 匿名结构体默认展平, `"-"` 跳过字段, 重复名称或递归结构会被拒绝.

标量支持带宽度检查的整数, 浮点数, 布尔值, 字符串, `time.Duration` 和 `encoding.TextUnmarshaler`; 切片用逗号分隔. 空字符串会清空字符串或产生空切片, 空数字则报错. CLI 接受 `-name=value`, `--name value`, `--enabled` 和 `--enabled=false`; 以 `--` 开头的值请用 `=`, 单独的 `--` 结束解析.

## 输入与输出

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

`Search` 先试每个原始路径, 再试追加扩展名的路径, 然后才进入下一个路径. 只有一个编解码器时它总是胜出; 有多个时, `From` 先忽略大小写匹配扩展名, 再用 `Match` 检查裁剪后的内容, 按 `Priority` 和声明顺序决胜. 解码器只执行一次, 解码失败会终止加载. 当 TOML, INI, dotenv 或 YAML 可能匹配同一输入时, 请只指定一个编解码器或明确扩展名.

| I/O | 行为 |
| --- | --- |
| `ordo.File(path)` | 可读, 可监听, 可保存. 保存会写同目录的临时文件, 同步后重命名覆盖, 并在支持的平台上保留权限位; 新文件使用 `0600`. 写入拒绝符号链接, 原子性取决于系统 rename 语义. |
| `ordo.FS{FS: files, Path: "app.json"}` | 读取任意 `fs.FS`, 包括 `embed.FS`. |
| `ordo.Bytes(data)` | 借用不可变字节. |
| `ordo.Reader(r)` | 缓存首次读取结果供重放; 由调用方关闭 `r`. |
| `ordo.Writer(w)` | 检查短写; 由调用方刷新并关闭 `w`. |
| `httpio.HTTP{URL: endpoint, Client: client}` | GET 读取至多 `MaxBytes` (默认 8 MiB), PUT 保存. 请设置客户端或 context 超时; origin 名称省略凭据, 路径和查询串. |

取消检查发生在各阶段之间以及文件重命名之前. HTTP 请求使用调用方的 context; 阻塞的读写器, 文件系统调用和原生编解码器无法仅靠 context 中断.

## 监听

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

- `New` 复制层列表; 之后请保持格式化器, 借用的数据和回调稳定.
- `Reload` 串行化写入. `Snapshot` 只有一次原子读取, 首次成功前为 nil. `Store.Save` 读取一个快照, 目标由调用方决定.
- 发布的值, 映射, 指针, 切片和 origin 都是只读的. 工厂需返回独立数据, 钩子不得保留候选值.
- `Watch` 在首次加载前完成订阅, 至少需要一个可监听层, 失败时按逆序关闭已获取的句柄. 每个 store 同时只有一个订阅, 通知会合并.
- `File` 每 250 ms 轮询标识, 大小, 权限和修改时间; 两次轮询之间的编辑可能漏掉. 其余情况请用 `Reload` 或自定义 `Watcher`.
- 值与 origin 未变化时沿用同一快照和版本号; `Loader.Equal` 可以替代 `reflect.DeepEqual`.
- 出错时保留上一个快照, 并以 `Err` 通知 `OnChange`. 回调同步执行, 不要在回调里调用 `Reload`, `Watch` 或 `Close`.
- 让监听绑定到所属 context, 或显式关闭以等待清理. store 不会关闭应用持有的资源.

## 错误

`LoadError` 报告阶段和 origin, 不打印解码输入; 用 `errors.Is` 和 `errors.As` 检查原因. 原生错误可能带有机密, 避免记录原始错误, 快照, 参数或编码结果. 保存会写入完整生效配置, 包括环境和 CLI 的覆盖值.
