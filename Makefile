.PHONY: build web test check release dev clean

BIN     := visitors
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

web/node_modules: web/package.json
	cd web && npm install --no-audit --no-fund
	@touch $@

# Vite empties web/dist, including the tracked .gitkeep that lets a clean
# checkout `go build` without a frontend; put it back.
web: web/node_modules
	cd web && npm run build
	@touch web/dist/.gitkeep

build: web
	go build -ldflags '$(LDFLAGS)' -o bin/$(BIN) ./cmd/visitors

check: web/node_modules
	go vet ./...
	cd web && npm run check

test: web/node_modules
	go test ./...
	cd web && npm test

# Static linux/arm64 binary for photon (Graviton). Build here, deploy the binary.
release: web
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o bin/$(BIN)-linux-arm64 ./cmd/visitors
	@echo "bin/$(BIN)-linux-arm64 ($(VERSION))"

# Go server on :8080 against a real provider; see README "Local development".
dev: build
	set -a; . ./.env; set +a; ./bin/$(BIN)

clean:
	rm -rf bin web/dist/assets web/dist/index.html
