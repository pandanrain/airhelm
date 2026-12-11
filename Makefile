.PHONY: all build build-all build-web install test clean

all: build

build-web:
	@[ -d web/node_modules ] || npm --prefix web ci
	@npm --prefix web run build

build: build-web
	@mkdir -p bin
	@CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/airhelm ./cmd/airhelm
	@CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/airhelm-server ./cmd/airhelm-server
	@echo "✓ Built bin/airhelm and bin/airhelm-server"

build-all: build-web
	@mkdir -p bin/dist
	@for target in "darwin/amd64" "darwin/arm64" "linux/amd64" "linux/arm64"; do \
		os="$${target%/*}"; arch="$${target#*/}"; \
		echo "Building $$os/$$arch..."; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags="-s -w" -o bin/dist/airhelm-$$os-$$arch ./cmd/airhelm; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags="-s -w" -o bin/dist/airhelm-server-$$os-$$arch ./cmd/airhelm-server; \
	done
	@echo "✓ Built cross-platform binaries in bin/dist/"

install: build
	@mkdir -p /usr/local/bin 2>/dev/null || true
	@cp bin/airhelm /usr/local/bin/airhelm && chmod 755 /usr/local/bin/airhelm
	@[ "$$(uname -s)" != "Darwin" ] || codesign -s - -f -i io.airhelm.agent /usr/local/bin/airhelm 2>/dev/null || true
	@echo "✓ Installed /usr/local/bin/airhelm"

test: build-web
	@npm --prefix web test
	@go test -count=1 ./...

clean:
	@rm -rf bin web/dist
