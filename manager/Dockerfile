# syntax=docker/dockerfile:1
#
# Build and test in containers; nothing is installed on the host.
#   --target tidy      writes go.mod / go.sum
#   --target test      go vet + go test
#   --target artifact  static binaries for linux/amd64 and linux/arm64
ARG GO_VERSION=1.26

FROM golang:${GO_VERSION} AS src
WORKDIR /src
COPY . .

FROM src AS tidy-run
RUN go mod tidy

FROM scratch AS tidy
COPY --from=tidy-run /src/go.mod /src/go.sum /

FROM src AS test
RUN go mod download && go vet ./... && go test ./...

FROM src AS build
# The output file name comes only from the build: pass --build-arg BIN_NAME=...
ARG BIN_NAME
# Directory holding one subdirectory per installed module (e.g. /opt/x/modules).
ARG BASE_DIR
ARG VERSION=dev
RUN test -n "$BIN_NAME" || { echo "BIN_NAME build arg is required" >&2; exit 1; }
RUN test -n "$BASE_DIR" || { echo "BASE_DIR build arg is required" >&2; exit 1; }
RUN set -e; for arch in amd64 arm64; do \
      CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath \
        -ldflags "-s -w -X main.version=${VERSION} -X main.baseDir=${BASE_DIR}" \
        -o "/out/${BIN_NAME}-linux-${arch}" ./cmd/main; \
    done

FROM scratch AS artifact
COPY --from=build /out/ /
