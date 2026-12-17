# syntax=docker/dockerfile:1@sha256:572cebbc2b15e6f84c077742952674889cb63cd5e9b80abdffcbe587b6f19183

FROM aquasec/trivy:0.77.0@sha256:6c905f47039ccead7e05e9c452b9a880e02d5a410d7eb6b70fa71fd9f7f54a36 AS trivy

FROM --platform=$BUILDPLATFORM golang:1.27-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
ENV GOTELEMETRY=off
ARG TARGETARCH
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH} go build \
    -trimpath \
    -ldflags="-s -w -X main.version=${VERSION}" \
    -o /vordr ./cmd/vordr

FROM alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e
# apk upgrade pulls Alpine security fixes that are newer than the pinned base image digest.
# hadolint ignore=DL3017
RUN apk upgrade --no-cache && apk add --no-cache ca-certificates
LABEL org.opencontainers.image.title="vordr" \
      org.opencontainers.image.description="Lightweight CVE scanner for homelab Docker stacks" \
      org.opencontainers.image.source="https://github.com/st0o0/vordr" \
      org.opencontainers.image.documentation="https://github.com/st0o0/vordr#readme" \
      org.opencontainers.image.licenses="MIT"
COPY --from=trivy /usr/local/bin/trivy /usr/local/bin/trivy
COPY --from=build /vordr /vordr
COPY LICENSE NOTICE /

HEALTHCHECK --interval=30s --timeout=10s --start-period=45s --retries=3 \
  CMD ["/vordr", "healthcheck"]

ENTRYPOINT ["/vordr"]
