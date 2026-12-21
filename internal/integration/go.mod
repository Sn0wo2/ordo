module github.com/Sn0wo2/ordo/internal/integration

go 1.27.0

require (
	github.com/Sn0wo2/ordo v0.1.0
	github.com/Sn0wo2/ordo/format/ini v0.1.0
	github.com/Sn0wo2/ordo/format/toml v0.1.0
	github.com/Sn0wo2/ordo/format/yaml v0.1.0
)

require (
	github.com/pelletier/go-toml/v2 v2.4.3 // indirect
	go.yaml.in/yaml/v4 v4.0.0 // indirect
	gopkg.in/ini.v1 v1.68.0 // indirect
)

replace (
	github.com/Sn0wo2/ordo => ../..
	github.com/Sn0wo2/ordo/format/ini => ../../format/ini
	github.com/Sn0wo2/ordo/format/toml => ../../format/toml
	github.com/Sn0wo2/ordo/format/yaml => ../../format/yaml
)
