VERSION  ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
REVISION ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
LDFLAGS  := -s -w -X main.version=$(VERSION) -X main.revision=$(REVISION)
GOFILES  := $(shell git ls-files '*.go')
COMPOSE  := docker compose -f deploy/compose/docker-compose.yml

.PHONY: all build test race vet fmt lint docs dashboards docker mock up-mock up-real down clean

all: fmt vet test build

build: ## Build bin/dnac2otel
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/dnac2otel ./cmd/dnac2otel

test:
	go test ./...

race:
	go test -race ./...

vet:
	go vet ./...

fmt:
	@out=$$(gofmt -l $(GOFILES)); if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

# Same version as the lint job in .github/workflows/ci.yml.
GOLANGCI_LINT_VERSION ?= v2.16.0

lint:
	go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION) run ./...

docs: ## Regenerate the metric table (docs/metrics.md and README) from a mock run
	go run ./cmd/dnac2otel docs > docs/metrics.md
	scripts/update-readme-metrics.sh docs/metrics.md README.md

dashboards: ## Regenerate grafana/dashboards
	go run ./tools/dashgen -out grafana/dashboards

docker:
	docker build --build-arg VERSION=$(VERSION) --build-arg REVISION=$(REVISION) -t dnac2otel:$(VERSION) .

mock: ## Run the mock Catalyst Center on :8080
	go run ./cmd/dnac2otel mock

up-mock: ## Grafana + mock + exporter (http://localhost:3000)
	$(COMPOSE) --profile mock up -d --build

up-real: ## Grafana + exporter against the Catalyst Center in deploy/compose/.env
	$(COMPOSE) --profile real up -d --build

down:
	$(COMPOSE) --profile mock --profile real down

clean:
	rm -rf bin dist coverage.out
