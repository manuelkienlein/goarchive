# syntax=docker/dockerfile:1.7

ARG GO_VERSION=1.26.4

FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-alpine AS build

ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
ARG COMMIT=none
ARG BUILD_DATE=unknown

WORKDIR /src

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

COPY main.go ./
COPY cmd ./cmd
COPY internal ./internal

RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build \
      -tags=nodynamic \
      -trimpath \
      -buildvcs=false \
      -ldflags="-s -w -X github.com/manuelkienlein/goarchive/cmd.Version=${VERSION} -X github.com/manuelkienlein/goarchive/cmd.Commit=${COMMIT} -X github.com/manuelkienlein/goarchive/cmd.Date=${BUILD_DATE}" \
      -o /out/goarchive . && \
    mkdir -p /runtime/data && \
    chown 65532:65532 /runtime/data

FROM gcr.io/distroless/static-debian12:nonroot AS runtime

COPY --from=build --chown=65532:65532 /runtime/data /data
COPY --from=build --chown=65532:65532 /out/goarchive /usr/local/bin/goarchive

ENV HOME=/data
WORKDIR /data
USER 65532:65532

ENTRYPOINT ["/usr/local/bin/goarchive"]
CMD ["--help"]
