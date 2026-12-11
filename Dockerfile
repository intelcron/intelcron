# IntelCron container image (ADR-0006, ADR-0011): one binary with the Angular UI embedded.
#   docker build -t intelcron --build-arg VERSION=1.2.3 .
# Multi-arch builds (amd64, arm64) happen in CI with buildx (.github/workflows/image.yml): the UI and the Go
# binary are built on the build machine's own platform (no emulation) and Go cross-compiles for the target.

# 1. Build the Angular UI (platform-independent output).
FROM --platform=$BUILDPLATFORM node:26.13.1-alpine AS ui
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/ ./
RUN npm run build

# 2. Build a static Go binary that embeds the UI, cross-compiled for the target platform.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS server
ARG TARGETOS TARGETARCH
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
COPY --from=ui /src/frontend/dist/intelcron/browser/ ./internal/platform/webui/dist/
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/intelcron ./cmd/intelcron

# 3. Minimal runtime: no shell, no package manager, runs as a non-root user.
FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=server /out/intelcron /intelcron
ENV INTELCRON_HTTP_ADDR=:8080
EXPOSE 8080
USER nonroot:nonroot
HEALTHCHECK --interval=30s --timeout=5s --start-period=30s CMD ["/intelcron", "health"]
ENTRYPOINT ["/intelcron"]
CMD ["serve"]
