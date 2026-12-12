# syntax=docker/dockerfile:1

# BuildKit sets BUILDPLATFORM; the default lets DSM's legacy builder work too.
ARG BUILDPLATFORM=linux/amd64
FROM --platform=$BUILDPLATFORM golang:1.27-trixie AS build
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/synology-share-quota-exporter .

# The exporter executes DSM's own btrfs binary, bind-mounted from the host,
# because upstream btrfs-progs cannot read DSM's quota implementation. The
# runtime image therefore provides glibc and that binary's shared libraries.
FROM debian:trixie-slim
RUN apt-get update \
    && apt-get install -y --no-install-recommends libblkid1 liblzo2-2 libuuid1 zlib1g \
    && rm -rf /var/lib/apt/lists/*
COPY --from=build /out/synology-share-quota-exporter /usr/local/bin/synology-share-quota-exporter
EXPOSE 9109
ENTRYPOINT ["/usr/local/bin/synology-share-quota-exporter"]
