# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM golang:1.24.9-alpine3.22 AS builder

ARG TARGETOS=linux
ARG TARGETARCH

RUN apk add --no-cache ca-certificates

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" \
    go build -trimpath -ldflags="-s -w" -o /out/turbo-node ./cmd/turbo-node && \
    mkdir -p /out/turbo-data

FROM scratch

COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=builder /out/turbo-node /turbo-node
COPY --from=builder --chown=65532:65532 /out/turbo-data /var/lib/turbo

ENV TURBO_NODE_DATA_DIR=/var/lib/turbo
VOLUME ["/var/lib/turbo"]
USER 65532:65532
ENTRYPOINT ["/turbo-node"]
