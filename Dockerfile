# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
ARG REVISION=unknown
WORKDIR /src
COPY go.mod go.sum ./
# A vendor/ directory (go mod vendor) is used when present, e.g. behind a
# TLS-intercepting proxy; otherwise modules are downloaded.
COPY . .
RUN [ -f vendor/modules.txt ] || go mod download
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION} -X main.revision=${REVISION}" \
    -o /out/dnac2otel ./cmd/dnac2otel

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/dnac2otel /usr/local/bin/dnac2otel
USER nonroot:nonroot
EXPOSE 9877
ENTRYPOINT ["/usr/local/bin/dnac2otel"]
