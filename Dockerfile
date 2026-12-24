# Stage 1: Build the React/TypeScript/ECharts SPA
FROM node:22-alpine AS frontend-builder

WORKDIR /src/web

COPY web/package.json web/package-lock.json ./
RUN npm ci

COPY web/ ./
RUN npm run build

# Stage 2: Build the static Go binary with embedded SPA assets
FROM golang:1.24-alpine AS go-builder

ARG TARGETOS
ARG TARGETARCH

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY --from=frontend-builder /src/web/dist/ ./internal/web/dist/

RUN CGO_ENABLED=0 \
    GOOS="${TARGETOS:-linux}" \
    GOARCH="${TARGETARCH:-$(go env GOARCH)}" \
    go build -trimpath -ldflags="-s -w" -o /out/fritz-dashboard ./cmd/fritz-dashboard

# Stage 3: Minimal non-root distroless runtime image
FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=go-builder /out/fritz-dashboard /fritz-dashboard

USER 65532:65532

EXPOSE 8080
VOLUME ["/data"]

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD ["/fritz-dashboard", "-healthcheck"]

ENTRYPOINT ["/fritz-dashboard"]
