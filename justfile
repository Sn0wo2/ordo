modules := ". ./format/ini ./format/toml ./format/yaml ./internal/integration"
lint_config := justfile_directory() + "/.golangci.yml"

lint:
    #!/bin/sh
    set -eu
    for dir in {{modules}}; do
        echo "==> lint $dir"
        (cd "$dir" && go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest run --config {{quote(lint_config)}})
    done

lint-fix:
    #!/bin/sh
    set -eu
    for dir in {{modules}}; do
        echo "==> lint $dir"
        (cd "$dir" && go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest run --config {{quote(lint_config)}} --fix)
    done

vet:
    #!/bin/sh
    set -eu
    for dir in {{modules}}; do
        echo "==> vet $dir"
        (cd "$dir" && go vet ./...)
    done

test:
    #!/bin/sh
    set -eu
    if [ "$(go env CGO_ENABLED)" = 1 ]; then
        race="-race"
    else
        race=""
    fi
    for dir in {{modules}}; do
        echo "==> test $dir"
        (cd "$dir" && go test $race ./...)
    done

build:
    #!/bin/sh
    set -eu
    for dir in {{modules}}; do
        echo "==> build $dir"
        (cd "$dir" && go build -mod=readonly ./...)
    done

security:
    #!/bin/sh
    set -eu
    for dir in {{modules}}; do
        echo "==> vulncheck $dir"
        (cd "$dir" && go run golang.org/x/vuln/cmd/govulncheck@latest ./...)
    done

check-deps:
    #!/bin/sh
    set -eu
    sh scripts/check-deps.sh

set-version version:
    #!/bin/sh
    set -eu
    sh scripts/set-version.sh {{quote(version)}}

ci: lint vet test security build check-deps

release:
    goreleaser release --clean

dry-release:
    goreleaser release --snapshot --clean
