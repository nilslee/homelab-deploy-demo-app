# syntax=docker/dockerfile:1

# ---- build ----
# Build on the runner's platform and cross-compile, so a multi-arch build needs no QEMU.
FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY . .

# The *_templ.go files are committed. pr.yaml fails if they are stale, so the image
# build does not need to run templ generate.
ARG TARGETOS=linux
ARG TARGETARCH=amd64
ARG VERSION=dev
ARG COMMIT=unknown
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath \
      -ldflags "-s -w -X main.version=${VERSION} -X main.commit=${COMMIT}" \
      -o /out/demo-app ./cmd/server

# ---- runtime ----
# Static distroless: no shell and no package manager, so fewer CVEs for Trivy to find,
# and a small image to push through Cloudflare.
FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /out/demo-app /app/demo-app
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/app/demo-app"]
