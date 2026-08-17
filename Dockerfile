# syntax=docker/dockerfile:1

# ---- Build stage ----
FROM --platform=$BUILDPLATFORM golang:1.26 AS builder
ARG TARGETOS=linux
ARG TARGETARCH=amd64
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/archive-tool ./cmd/archive

# ---- Runtime stage ----
FROM alpine:3.20 AS runtime
COPY --from=builder /out/archive-tool /usr/local/bin/archive-tool
ENTRYPOINT ["archive-tool"]
