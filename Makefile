.PHONY: all build build-all build-web install codesign-setup test clean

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

codesign-setup: build
	@AIRHELM_AUTO_CREATE_CODESIGN_CERT=1 ./bin/airhelm _codesign --create

install: build
	@mkdir -p /usr/local/bin 2>/dev/null || true
	@cp bin/airhelm /usr/local/bin/airhelm && chmod 755 /usr/local/bin/airhelm
	@if [ "$$(uname -s)" = "Darwin" ]; then \
		./bin/airhelm _codesign --target /usr/local/bin/airhelm || true; \
	fi
	@echo "✓ Installed /usr/local/bin/airhelm"

test: build-web
	@npm --prefix web test
	@go test -count=1 ./...

clean:
	@rm -rf bin web/dist
