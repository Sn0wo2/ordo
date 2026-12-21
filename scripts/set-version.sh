#!/bin/sh
set -eu

version=${1:-}
test -n "$version" || {
	echo "usage: scripts/set-version.sh v0.2.0" >&2
	exit 1
}

for dir in format/ini format/toml format/yaml; do
	go -C "$dir" mod edit -require=github.com/Sn0wo2/ordo@"$version"
done

go -C internal/integration mod edit \
	-require=github.com/Sn0wo2/ordo@"$version" \
	-require=github.com/Sn0wo2/ordo/format/ini@"$version" \
	-require=github.com/Sn0wo2/ordo/format/toml@"$version" \
	-require=github.com/Sn0wo2/ordo/format/yaml@"$version"

node scripts/check-modules.js "$version"
echo "module requirements updated"
