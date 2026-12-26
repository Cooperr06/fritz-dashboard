# Stage 1: Build the React/TypeScript/ECharts SPA natively on the builder platform
FROM --platform=$BUILDPLATFORM node:26-alpine AS frontend-builder

WORKDIR /src/web

COPY web/package.json web/package-lock.json ./
RUN --mount=type=cache,target=/root/.npm \
    npm ci --prefer-offline --no-audit --no-fund

COPY web/ ./
RUN npm run build

# Stage 2: Cross-compile the static Go binary with embedded SPA assets natively
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS go-builder

WORKDIR /src

# Keep /go/pkg/mod inside the layer (not a cache mount) so BuildKit mode=max exports it to GHA cache.
COPY go.mod go.sum ./
RUN go mod download

COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY --from=frontend-builder /src/web/dist/ ./internal/web/dist/

ARG TARGETOS
ARG TARGETARCH
ARG TARGETVARIANT

RUN --mount=type=cache,id=go-build-${TARGETOS}-${TARGETARCH}-${TARGETVARIANT},target=/root/.cache/go-build \
    set -eu; \
    GOARM=""; \
    if [ "${TARGETARCH:-}" = "arm" ] && [ -n "${TARGETVARIANT:-}" ]; then \
        GOARM="${TARGETVARIANT#v}"; \
    fi; \
    CGO_ENABLED=0 \
    GOOS="${TARGETOS:-linux}" \
    GOARCH="${TARGETARCH:-$(go env GOARCH)}" \
    GOARM="${GOARM}" \
    go build -trimpath -ldflags="-s -w" -o /out/fritz-dashboard ./cmd/fritz-dashboard

# Stage 3: Minimal non-root distroless runtime image
FROM gcr.io/distroless/static-debian13:nonroot

COPY --from=go-builder /out/fritz-dashboard /fritz-dashboard

USER 65532:65532

EXPOSE 8080
VOLUME ["/data"]

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD ["/fritz-dashboard", "-healthcheck"]

ENTRYPOINT ["/fritz-dashboard"]
