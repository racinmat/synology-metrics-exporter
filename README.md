# synology-metrics-exporter

Prometheus exporter for Synology DSM shared-folder quotas. It runs in a
container on the NAS it monitors and exports each shared folder's used bytes
and, if set, its quota.

## How it works

On every scrape the exporter:

1. discovers shared folders on each configured volume: top-level Btrfs
   subvolumes whose names do not start with `@` or `#` (DSM-internal data);
2. runs DSM's own `btrfs qgroup show -reF --raw <share>` for each share and
   reads the referenced size (`rfer`) and its limit (`max_rfer`).

Nothing is cached, and nothing talks to the network or DSM's Web API. No DSM
account or password is needed.

Why DSM's own `btrfs` binary rather than one in the image: DSM uses its own
quota implementation. Upstream `btrfs-progs` reports "quotas not enabled",
and DSM exposes no qgroup data in sysfs. The exporter therefore executes the
host's `/sbin/btrfs`, bind-mounted read-only. The image is Debian-based so
it provides glibc and the binary's libraries: `libuuid`, `libblkid`, `zlib`,
and `lzo2`. The local `synowebapi` command was also evaluated. It was
rejected because it needs many DSM libraries and runs with administrative
rights.

## Metrics

| Metric | Labels | Meaning |
|---|---|---|
| `synology_share_quota_used_bytes` | `share`, `volume` | Bytes referenced by the share. |
| `synology_share_quota_limit_bytes` | `share`, `volume` | Share quota in bytes. **Absent** for shares without a quota. |
| `synology_share_quota_collection_success` | | `1` if every volume and share was collected in this scrape, else `0`. |
| `synology_share_quota_collection_duration_seconds` | | Duration of this collection, including waiting for a concurrent one. |
| `synology_share_quota_collection_failed_shares` | | Discovered shares whose quota could not be read. Volume discovery failures only set `collection_success` to `0`. |

`volume` is the DSM volume path, such as `/volume1`. Mount each volume at
the same path inside the container.

A share that fails is omitted from that scrape: there are no stale or zero
values. The other shares are still exported. The exporter uses a private
registry, so it exposes no Go runtime or process series. Values are float64
gauges, exact up to 2^53 bytes (8 PiB).

Example queries:

```promql
# Fraction of quota used; unlimited shares have no limit series
synology_share_quota_used_bytes / (synology_share_quota_limit_bytes > 0)

# Collection problems, and a missing or down target
synology_share_quota_collection_success == 0
up{job="synology-share-quota"} == 0
absent_over_time(up{job="synology-share-quota"}[5m])
```

Reasonable alert thresholds for the ratio are `0.8` (warning) and `0.95`
(critical).

## Configuration

| Variable | Default | Meaning |
|---|---|---|
| `QUOTA_VOLUMES` | required | Comma-separated volume paths, for example `/volume1,/volume2`. |
| `BTRFS_BINARY` | `/usr/local/sbin/btrfs` | Path of DSM's `btrfs` binary inside the container. |
| `LISTEN_ADDR` | all interfaces | Listen address. |
| `LISTEN_PORT` | `9109` | Listen port. |
| `LOG_LEVEL` | `INFO` | `DEBUG`, `INFO`, `WARN` or `ERROR`. |
| `COLLECTION_TIMEOUT_SECONDS` | `10` | Deadline for one whole collection (at most 300). Keep it below the scrape timeout. |

Invalid configuration or a missing `btrfs` binary stops the exporter at
startup. Logs contain volumes, counts, and classified errors, never share
names or command output.

## Deployment (Portainer / Compose)

Add the service to the stack that runs vmagent, on its `vmagent-net`
network. Do not publish a host port. Pin an image tag rather than `latest`.

```yaml
services:
  synology-share-quota-exporter:
    image: ghcr.io/racinmat/synology-metrics-exporter:0.1.0
    container_name: synology-share-quota-exporter
    restart: unless-stopped
    environment:
      QUOTA_VOLUMES: /volume1,/volume2
    volumes:
      - /sbin/btrfs:/usr/local/sbin/btrfs:ro
      - /volume1:/volume1:ro
      - /volume2:/volume2:ro
    read_only: true
    user: "0:0"
    cap_drop: [ALL]
    # Reading qgroups uses a privileged Btrfs ioctl. Try without this first;
    # keep it only if quota reads fail with "operation not permitted".
    cap_add: [SYS_ADMIN]
    security_opt: [no-new-privileges:true]
    networks: [vmagent-net]
```

Notes on the required access:

- The container runs as root: Btrfs qgroup ioctls are privileged.
- The volume mounts are read-only but expose file contents to the container.
  The exporter itself only lists top-level entries and passes share paths to
  `btrfs`.
- `CAP_SYS_ADMIN` is powerful. All other capabilities are dropped,
  `no-new-privileges` is set, and the root filesystem is read-only.
- The host binary is executed with a fixed argument list and no shell. HTTP
  requests cannot influence the command.

Add this scrape job to vmagent's `scrape_configs`, leaving other jobs and
the external labels unchanged:

```yaml
- job_name: synology-share-quota
  scrape_interval: 60s
  scrape_timeout: 15s
  static_configs:
    - targets: ['synology-share-quota-exporter:9109']
```

Update the configuration file mounted by vmagent on the NAS, then reload or
redeploy vmagent. Verify:

1. From the same Docker network, `/metrics` shows
   `synology_share_quota_collection_success 1`. Compose may prefix the
   network name; check it with `docker network ls`.
2. The number of `used_bytes` series matches the shares in DSM's Control
   Panel. Usage and quotas match the GUI within its rounding.
3. vmagent's `/targets` page shows the job `UP`, and
   `{job="synology-share-quota"}` appears in Grafana Explore.

Check `collection_success` separately from `up`: a successful HTTP scrape
does not imply successful quota collection. If the target is up but shares
are missing, set `LOG_LEVEL=DEBUG` and check the classified errors.

## Limitations

- Tested on DSM 7.4 on amd64 (DS1621+). The arm64 image is built but
  untested; DSM's `btrfs` must be able to run against Debian's libraries.
- Discovery relies on DSM's layout (shares are top-level subvolumes, internal
  data is prefixed with `@` or `#`). A future DSM change could break it.
  Compare the inventory with the GUI after DSM upgrades.
- Only plain level-0 qgroups with a referenced limit are supported. Shares
  whose qgroup has parents or an exclusive limit, and any output with
  warnings on stderr (such as inconsistent qgroups during a rescan), are
  reported as failures rather than guessed.
- ext4 volumes and user/group quotas are not supported. Snapshots, encrypted
  shares, and limited shares on a second volume have not been tested.

## Development

Requires Go 1.27.

```sh
gofmt -l .
go vet ./...
go test -race ./...
docker build -t synology-share-quota-exporter .
```

Tests use invented fixtures and a fake `btrfs` script; they do not need a NAS.
Pushing a `v*` tag publishes a multi-architecture image to GHCR.

Licensed under the [MIT License](LICENSE).
