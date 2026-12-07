# syntax=docker/dockerfile:1@sha256:572cebbc2b15e6f84c077742952674889cb63cd5e9b80abdffcbe587b6f19183

FROM aquasec/trivy:0.76.2@sha256:8f6bb947dbc528902e11f2f5be52f7b519f6a39d5d148f41166f2040499768fb AS trivy

FROM --platform=$BUILDPLATFORM golang:1.27-alpine@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280 AS build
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

FROM alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf
RUN apk add --no-cache ca-certificates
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
