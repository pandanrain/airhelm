# Stage 1: Build Vue 3 PWA frontend bundle
FROM node:22-alpine AS web-builder
WORKDIR /src
COPY web/package.json web/package-lock.json ./web/
RUN npm --prefix web ci
COPY web/ ./web/
COPY scripts/ ./scripts/
RUN npm --prefix web run build

# Stage 2: Build pure-Go static airhelm-server binary (CGO_ENABLED=0)
FROM golang:1.26-alpine AS go-builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web-builder /src/web/dist ./web/dist
ARG VERSION=dev
ARG COMMIT=
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags="-s -w -X main.buildVersion=${VERSION} -X main.buildCommit=${COMMIT}" \
    -o /out/airhelm-server ./cmd/airhelm-server

# Stage 3: Minimal alpine runtime image (non-root)
FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata wget && \
    addgroup -S airhelm && adduser -S -G airhelm -h /app airhelm
WORKDIR /app
COPY --from=go-builder /out/airhelm-server /usr/local/bin/airhelm-server
RUN mkdir -p /data/airhelm-server /app/bin && \
    printf 'addr: "0.0.0.0:6790"\ndata_dir: "/data/airhelm-server"\nbin_dir: "/app/bin"\nenroll_mode: "open"\n' > /app/config.yaml && \
    chmod 600 /app/config.yaml && \
    chown -R airhelm:airhelm /data/airhelm-server /app
USER airhelm
VOLUME ["/data/airhelm-server"]
EXPOSE 6790
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
    CMD wget -qO- http://127.0.0.1:6790/healthz >/dev/null || exit 1
ENTRYPOINT ["/usr/local/bin/airhelm-server", "-config", "/app/config.yaml"]
