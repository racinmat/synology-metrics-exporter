# synology-metrics-exporter
Exporter for metrics specific to Synology NAS

This is a basic service scaffold. It currently exposes Go runtime and process
metrics, but does not yet collect Synology-specific metrics.

Requires Go 1.23 or later.

Run the exporter:

```sh
go run .
```

Metrics are available at `http://localhost:9090/metrics`. Use
`-web.listen-address` to change the listening address, for example:

```sh
go run . -web.listen-address=127.0.0.1:9100
```

Build a binary with `go build .`.
