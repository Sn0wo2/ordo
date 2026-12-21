MODULES := . ./format/ini ./format/toml ./format/yaml ./internal/integration
LINT_MODULES := $(MODULES)
RACE := $(if $(filter 1,$(shell go env CGO_ENABLED)),-race)
LINT_CONFIG := $(CURDIR)/.golangci.yml
LINT := go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
VULN := go run golang.org/x/vuln/cmd/govulncheck@latest

.PHONY: lint lint-fix vet test build security check-deps set-version ci release dry-release

lint:
	@set -e; for dir in $(LINT_MODULES); do echo "==> lint $$dir"; (cd "$$dir" && $(LINT) run --config "$(LINT_CONFIG)"); done

lint-fix:
	@set -e; for dir in $(LINT_MODULES); do echo "==> lint $$dir"; (cd "$$dir" && $(LINT) run --config "$(LINT_CONFIG)" --fix); done

vet:
	@set -e; for dir in $(MODULES); do echo "==> vet $$dir"; (cd "$$dir" && go vet ./...); done

test:
	@set -e; for dir in $(MODULES); do echo "==> test $$dir"; (cd "$$dir" && go test $(RACE) ./...); done

build:
	@set -e; for dir in $(MODULES); do echo "==> build $$dir"; (cd "$$dir" && go build -mod=readonly ./...); done

security:
	@set -e; for dir in $(MODULES); do echo "==> vulncheck $$dir"; (cd "$$dir" && $(VULN) ./...); done

check-deps:
	@set -e; \
	test "$$(go list -m all | wc -l)" -eq 1; \
	test ! -e go.sum; \
	for dep in $$(go list -deps -f '{{if not .Standard}}{{.ImportPath}}{{end}}' ./... | sed '/^$$/d'); do \
		case "$$dep" in github.com/Sn0wo2/ordo|github.com/Sn0wo2/ordo/*) ;; *) echo "unexpected core dependency: $$dep"; exit 1 ;; esac; \
	done; \
	for pair in "format/ini:gopkg.in/ini.v1" "format/toml:github.com/pelletier/go-toml/v2" "format/yaml:go.yaml.in/yaml/v4"; do \
		dir="$${pair%%:*}"; allowed="$${pair#*:}"; \
		(cd "$$dir" && go list -deps -f '{{if not .Standard}}{{.ImportPath}}{{end}}' ./... | sed '/^$$/d' | while read -r dep; do \
			case "$$dep" in github.com/Sn0wo2/ordo|github.com/Sn0wo2/ordo/*|"$$allowed"|"$$allowed"/*) ;; *) echo "unexpected dependency $$dep in $$dir"; exit 1 ;; esac; \
		done); \
	done
	@echo "module isolation verified"

set-version:
	@test -n "$(VERSION)" || { echo "usage: make set-version VERSION=v0.2.0"; exit 1; }
	@set -e; for dir in format/ini format/toml format/yaml; do \
		go -C "$$dir" mod edit -require=github.com/Sn0wo2/ordo@$(VERSION); \
	done
	@go -C internal/integration mod edit \
		-require=github.com/Sn0wo2/ordo@$(VERSION) \
		-require=github.com/Sn0wo2/ordo/format/ini@$(VERSION) \
		-require=github.com/Sn0wo2/ordo/format/toml@$(VERSION) \
		-require=github.com/Sn0wo2/ordo/format/yaml@$(VERSION)
	@node scripts/check-modules.js $(VERSION)
	@echo "module requirements updated"

ci: lint vet test security build check-deps

release:
	goreleaser release --clean

dry-release:
	goreleaser release --snapshot --clean
