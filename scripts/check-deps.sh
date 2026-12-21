#!/bin/sh
set -eu

test "$(go list -m all | wc -l)" -eq 1
test ! -e go.sum

deps=$(go list -deps -f '{{if not .Standard}}{{.ImportPath}}{{end}}' ./... | sed '/^$/d')
for dep in $deps; do
	case "$dep" in
		github.com/Sn0wo2/ordo|github.com/Sn0wo2/ordo/*) ;;
		*)
			echo "unexpected core dependency: $dep" >&2
			exit 1
			;;
	esac
done

for pair in "format/ini:gopkg.in/ini.v1" "format/toml:github.com/pelletier/go-toml/v2" "format/yaml:go.yaml.in/yaml/v4"; do
	dir=${pair%%:*}
	allowed=${pair#*:}
	deps=$(cd "$dir" && go list -deps -f '{{if not .Standard}}{{.ImportPath}}{{end}}' ./... | sed '/^$/d')
	for dep in $deps; do
		case "$dep" in
			github.com/Sn0wo2/ordo|github.com/Sn0wo2/ordo/*|"$allowed"|"$allowed"/*) ;;
			*)
				echo "unexpected dependency $dep in $dir" >&2
				exit 1
				;;
		esac
	done
done

echo "module isolation verified"
