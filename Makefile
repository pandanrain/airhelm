.PHONY: all help build build-all build-web desktop-macos desktop-windows test clean install up-remote deploy codesign-setup

REMOTE_DIR       ?= $(HOME)/.airhelm-public
VERSION          ?= $(shell git describe --tags --always --dirty 2>/dev/null | sed 's/^v//' || echo dev)
COMMIT           ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
LDFLAGS          := -s -w -X main.buildVersion=$(VERSION) -X main.buildCommit=$(COMMIT)

all: build

help: ## 显示常用命令
	@awk 'BEGIN {FS = ":.*## "} /^[a-zA-Z0-9_-]+:.*## / {printf "  make %-15s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

# ── Build & Test ──────────────────────────────────────────────────────────
build: build-web ## 构建前端与 bin/airhelm、bin/airhelm-server
	@mkdir -p bin
	@CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o bin/airhelm ./cmd/airhelm
	@CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o bin/airhelm-server ./cmd/airhelm-server
	@echo "✓ Built bin/airhelm and bin/airhelm-server ($(VERSION))"

desktop-macos: build-web ## 构建 macOS 菜单栏桌面版 (Airhelm.app + DMG/ZIP)
	@VERSION="$(VERSION)" bash scripts/build-macos-app.sh

desktop-windows: ## 构建 Windows 托盘桌面版 (AirhelmDesktop.exe + ZIP)
	@VERSION="$(VERSION)" COMMIT="$(COMMIT)" bash scripts/build-windows-desktop.sh

build-all: build-web ## 交叉编译四平台产物至 bin/dist/
	@mkdir -p bin/dist
	@for target in "darwin/amd64" "darwin/arm64" "linux/amd64" "linux/arm64"; do \
		os="$${target%/*}"; arch="$${target#*/}"; \
		echo "Building $$os/$$arch..."; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags="$(LDFLAGS)" -o bin/dist/airhelm-$$os-$$arch ./cmd/airhelm; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags="$(LDFLAGS)" -o bin/dist/airhelm-server-$$os-$$arch ./cmd/airhelm-server; \
	done
	@echo "✓ Built cross-platform binaries in bin/dist/"

test: build-web ## 运行前端与全量 Go 测试 (与 CI 对齐)
	@npm --prefix web test
	@go vet ./...
	@go test -race -count=1 ./...

clean: ## 清理构建产物
	@rm -rf bin web/dist

# ── Install & Remote ──────────────────────────────────────────────────────
install: build ## 安装 /usr/local/bin/airhelm、airhelm-server 与 airhelm-pub
	@mkdir -p /usr/local/bin 2>/dev/null || true
	@cp bin/airhelm /usr/local/bin/.airhelm.tmp && chmod 755 /usr/local/bin/.airhelm.tmp
	@if [ "$$(uname -s)" = "Darwin" ]; then \
		./bin/airhelm _codesign --target /usr/local/bin/.airhelm.tmp || true; \
	fi
	@mv -f /usr/local/bin/.airhelm.tmp /usr/local/bin/airhelm
	@cp bin/airhelm-server /usr/local/bin/.airhelm-server.tmp && chmod 755 /usr/local/bin/.airhelm-server.tmp
	@mv -f /usr/local/bin/.airhelm-server.tmp /usr/local/bin/airhelm-server
	@printf '#!/bin/sh\nexport AIRHELM_DIR="$${AIRHELM_DIR:-$(REMOTE_DIR)}"\nexec /usr/local/bin/airhelm "$$@"\n' > /usr/local/bin/airhelm-pub
	@chmod 755 /usr/local/bin/airhelm-pub
	@echo "✓ Installed /usr/local/bin/airhelm, airhelm-server and airhelm-pub"

up-remote: ## 后台启动隔离客户端连接远程 Server (读取 $(REMOTE_DIR)/config.yaml，或传 REMOTE_SERVER=...)
	@AIRHELM_DIR="$(REMOTE_DIR)" /usr/local/bin/airhelm up -d --no-pair $(if $(strip $(REMOTE_SERVER)),--server "$(REMOTE_SERVER)")

deploy: build-web ## 部署 airhelm-server 到远端 (用法: make deploy DEPLOY_HOST=<ssh-host>)
	@DEPLOY_HOST="$(DEPLOY_HOST)" bash scripts/deploy-server.sh

# ── Internal Helpers ──────────────────────────────────────────────────────
build-web:
	@[ -d web/node_modules ] || npm --prefix web ci
	@npm --prefix web run build

codesign-setup: build
	@AIRHELM_AUTO_CREATE_CODESIGN_CERT=1 ./bin/airhelm _codesign --create
