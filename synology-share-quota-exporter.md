# Synology shared-folder quota exporter: implementation plan

## Goal and scope

Build a small Prometheus exporter for DSM shared-folder quota usage and
limits. It runs in a container on the NAS it monitors. Discover shares
automatically across the configured volumes, including unlimited shares.

Do not export CPU, disk health, volume capacity, user/group quotas, or
container metrics. A dashboard and alerts are outside the first
implementation; document example PromQL instead. The existing monitoring
configuration lives in a separate repository: provide integration
instructions rather than modifying that repository.

The target is DSM 7 on a Btrfs-based Synology NAS. Support other DSM
versions and architectures only after testing; build amd64 and arm64 images
if straightforward. The target scrape interval is 60 seconds with a
15-second scrape timeout. Do not increase scrape frequency merely to make
the data fresher: it also increases remote-write samples.

## What is known and what is not

Read-only checks on the target NAS established that:

- The local `synowebapi` share-list operation returned quota fields and a
  total, without a network login, when run as host root.
- The installed Btrfs tools returned raw qgroup usage and limits for tested
  shares on both volumes. Unlimited shares showed `none` as the limit.
- The tested qgroup values appeared consistent with DSM's GUI, within its
  displayed rounding. One limited share's API values were also consistent
  with its qgroup values after MiB-to-byte conversion.

These observations are not proof for every share, DSM version, snapshot
configuration, quota status, or value returned by the API. In particular,
neither approach has yet been proven to work safely **inside the container**.
Do not include real share names, descriptions, UUIDs, hostnames, credentials,
or unredacted DSM output in source code, fixtures, documentation, or logs.
Synthetic fixtures must use invented data.

## Phase 1 outcome (decision)

Container probes on the target NAS (DSM 7.4, amd64) produced these anonymized
findings:

- **A rejected.** Mounting only `synowebapi` into a glibc container fails
  because DSM-specific libraries such as `libwebapi-DSM5.so` are missing.
  Making it work would need many host libraries plus DSM's administrative
  runner, which is a broader boundary than B.
- **Upstream btrfs-progs is unusable.** btrfs-progs 6.11 in a container with
  `CAP_SYS_ADMIN` reports "quotas not enabled" for every share. DSM uses
  its own quota implementation, and DSM exposes no qgroup directories in
  sysfs.
- **B is selected, using DSM's own binary.** Host `/sbin/btrfs` (DSM's
  btrfs-progs v4.0) depends only on `libuuid.so.1`, `libblkid.so.1`,
  `libz.so.1`, `liblzo2.so.2`, and glibc. It is bind-mounted read-only into a
  Debian slim image that provides those libraries. Host runs of the same
  binary matched the DSM GUI.
- **Discovery.** Shares are top-level Btrfs subvolume roots (inode 256 on
  a Btrfs filesystem) whose names do not start with `@` or `#`. On the
  target this found exactly the shares the GUI lists on both volumes, out of
  hundreds of mostly `@`-prefixed subvolumes. This check needs `stat` and
  `statfs` only, with no extra capabilities. It relies on DSM's layout, which
  is documented as a limitation.
- **The `volume` label** is the DSM volume path (for example `/volume1`).
  Volumes are mounted at the same path inside the container.
- **A volume discovery failure** sets `collection_success` to 0 and skips
  that volume; other volumes are still exported.
- **Configuration.** `DSM_TIMEOUT_SECONDS` is named
  `COLLECTION_TIMEOUT_SECONDS`. `QUOTA_VOLUMES` (required) and
  `BTRFS_BINARY` (default `/usr/local/sbin/btrfs`) are added.
- **Verified in the container:** DSM's binary runs against Debian's
  libraries, and discovery finds all shares on both volumes. Without
  `CAP_SYS_ADMIN` every qgroup query fails with "operation not permitted",
  so the capability is required.
- **Still to verify on the NAS before release:**
  - that values match the DSM GUI with `CAP_SYS_ADMIN` granted;
  - that DSM's binary prints nothing on stderr for healthy shares (any stderr output
    is treated as a failure).

Sections A–C below are kept as the evaluation record.

## Phase 1: choose a local source before implementation

Prefer a local solution, even if it needs additional container permissions,
but measure and document the access it actually requires. Test the following
in order using read-only operations. Do not change quota settings, enable
quotas, start a rescan, or mount the host root filesystem for convenience.

### A. Local DSM API command

Test whether a container can execute the DSM-provided `synowebapi` share-list
operation, with the necessary libraries and IPC, without broadly exposing
the host. It can supply both discovery and quota data in one operation,
potentially avoiding a separate qgroup parser and DSM password.

Host-side execution as root was observed to use an administrative runner.
Treat this interface as **administrative and potentially write-capable**,
not as read-only merely because the exporter invokes a read method. Determine
the minimum host mounts, IPC access, user, capabilities, and writable paths
needed. Host binaries, libraries, sockets, and their compatibility across DSM
updates are unverified. Do not assume that mounting just the executable works.
Never expose a generic command interface to the network.

Validate:

- Start with this read-only operation. Run the same command in the candidate
  container and compare its sanitized results with the host baseline:

  ```sh
  /usr/syno/bin/synowebapi --exec api=SYNO.Core.Share method=list version=1 \
    'shareType="all"' 'additional=["share_quota"]'
  ```

- `SYNO.Core.Share` list with `additional` as a JSON array, including
  discovery of all intended shares and `total` agreement. Compare with DSM
  GUI, including shares with and without a limit and both volumes. Check
  visibility independently: malformed parameters can produce a
  successful response with an empty list.
- Actual output framing, exit status, error responses, numeric fields,
  `share_quota_status` variants, pagination or truncation, and behavior on
  inaccessible shares. The command can print non-JSON lines before JSON.
- For each applicable status, compare usage and limit against GUI and raw
  qgroups on representative limited and unlimited shares, including an
  empty share where available. Check `quota_value` and `share_quota_used`
  independently. MiB (`value × 1,048,576`) and a zero API limit meaning
  unlimited are candidates, not defaults. Record GUI units and rounding,
  decimal precision, and verified sentinel values for each supported status.
- Startup and scraping after a container restart; document DSM-version and
  host dependency limitations.

If these checks pass with an acceptable privilege boundary, use this single
source for the first implementation. Invoke a fixed executable and fixed
argument list without a shell; do not let an HTTP request select an API,
method, command, or argument.

### B. Btrfs qgroups

If the local DSM command is unusable or requires broader access than the
qgroup approach, evaluate `btrfs qgroup show -reF --raw` inside the container.
Bind only the required volumes, read-only, and establish the minimum
capabilities and permissions empirically. A read-only mount prevents ordinary
file writes but still exposes file contents and does not by itself make
privileged ioctls safe. `CAP_SYS_ADMIN`, privileged mode, and host mounts
expand the attack surface; justify every requirement and prefer the least
powerful working configuration.

The qgroup command does not by itself discover DSM shared-folder names.
Identify and validate a local DSM share inventory that can be read from the
container, handles Unicode and spaces, identifies the correct volume and
share root, and matches the GUI. A directory listing, Samba configuration,
or subvolume list must not be assumed to be a complete DSM share inventory.
If there is no reliable local inventory, this approach does not satisfy
automatic discovery.

Verify the container tool's output and options against the DSM-provided
version. Parse raw bytes, not human-readable output. A qgroup query may return
ancestor groups: validate how to associate the correct qgroup with a share
and when its referenced limit corresponds to the DSM shared-folder limit.
The host baseline used `rfer` for usage and `max_rfer` for the limit, with
`none` indicating no limit. Validate both columns in the container; do not
substitute `excl` for `rfer`.
Ambiguous hierarchies, exclusive limits, missing groups, unavailable shares,
or unverified semantics must be reported as failures rather than guessed.
Account for quota consistency/rescan state where it can be detected; do not
silently treat inconsistent data as valid. Validate snapshot and quota-status
behavior against DSM before claiming support.

### C. If neither local approach passes

Stop and present the concrete privilege and compatibility trade-offs before
implementing a fallback. The fallback candidate is DSM's HTTPS API using a
dedicated account and the same share-list operation. A container's
`localhost` is not normally the host's; host networking or another verified
local route may be needed. TLS verification, session handling, credential
files, API permissions, and bounded timeouts remain necessary.

If that fallback is selected:

- Discover endpoint paths and supported versions with `SYNO.API.Info`,
  authenticate with `SYNO.API.Auth`, and verify the HTTP method, parameters,
  and whether `SynoToken` or pagination is needed on the target DSM. Retry
  once on confirmed SID expiry within the original deadline, not on bad
  credentials or permission errors.
- Try a dedicated non-admin account first and compare its inventory with
  the GUI. If full visibility requires admin privileges, use a dedicated
  account and record the reason. Keep the unique password in a separately
  mounted read-only secret file readable only by the intended account or
  process. If an environment variable is supported for local development,
  reject simultaneous password sources at startup.
- Verify HTTPS certificates and hostnames for login and collection.
  Mount a trusted custom CA if needed; do not disable verification in
  deployment instructions. Sanitize errors to operation, HTTP status, DSM
  code, or counts; never log passwords, SIDs, tokens, or credential-bearing
  URLs. Test TLS, authentication, and session expiry with `httptest`.

Do not silently enable `privileged`, grant `CAP_SYS_ADMIN`, expose host
administrative IPC, or switch to network authentication merely to make a
probe pass. Do not add a host-side scheduler: the agreed deployment must
run in a container.

## Metric contract

Use the Prometheus Go client and a custom collector. All metrics are
gauges; only the per-share usage and limit metrics have `share` and `volume`
labels. Use the DSM volume name, not the container mount path.

| Metric | Meaning |
|---|---|
| `synology_share_quota_used_bytes` | Verified current usage of the share in bytes. |
| `synology_share_quota_limit_bytes` | Verified limit in bytes; **omit** for an unlimited share. |
| `synology_share_quota_collection_success` | `1` only if discovery and every required share collected successfully; otherwise `0`. |
| `synology_share_quota_collection_duration_seconds` | Duration of this collection, including discovery and waiting for any collection lock. |
| `synology_share_quota_collection_failed_shares` | Number of known shares that failed in this collection. A discovery-level failure can yield zero; use `collection_success` to detect it. |

Collection is synchronous on scrape, without a background timer or cache.
Export only current results. For a per-share failure, omit both quota metrics
for that share, continue with other shares when possible, and set overall
success to `0`. Unlimited is not a failure: export usage and omit its limit.
If the discovery response itself cannot be trusted (for example, an invalid
envelope or a mismatched total), emit only collection metrics. Treat a
missing inventory differently from a validated empty list: the former fails
collection, the latter succeeds with no quota metrics. Never fill missing
quota data with zero or reuse old results.
An HTTP-successful `/metrics` response does not imply a successful DSM
collection.

Use a private Prometheus registry so the exporter does not add unnecessary
Go runtime and process series to the user's remote-write budget. For about
10–15 shares this produces at most two quota series per share plus the
collection gauges; Prometheus still scrapes each exported series every
60 seconds even if the value is unchanged.

Example queries:

```promql
synology_share_quota_used_bytes / (synology_share_quota_limit_bytes > 0)
```

```promql
synology_share_quota_collection_success == 0
```

```promql
up{job="synology-share-quota"} == 0
```

The ratio excludes unlimited shares because they have no limit series; the
positive-limit filter also prevents division by zero. Example alert thresholds
are `0.8` (warning) and `0.95` (critical). `up == 0` does not catch a
disappeared target; use `absent_over_time(up{job="synology-share-quota"}[5m])`
and account for Grafana's no-data behavior. Alert and dashboard provisioning
are not part of this implementation.

## Implementation

1. Perform the local-source probes above and record only anonymized,
   non-sensitive findings and the chosen access model.
2. Keep the existing repository and Go module. Use a small package for the
   chosen source and a separate collector; avoid extra frameworks or a
   general configuration system. Pin Go 1.27 in `go.mod` and a matching
   supported patch release in the container build. Do not implement multiple
   backends unless a validated deployment actually needs them.
3. Implement a typed share quota model that distinguishes unlimited,
   missing, and invalid values. Validate numbers, duplicate label pairs,
   share/volume mapping, complete discovery, and source errors. Convert only
   verified units, preserving fractional input until conversion. Prometheus
   samples are float64, so document their precision limitations.
4. Configure the listen address, port, log level, collection timeout, and
   required volume mappings through environment variables. Use `LISTEN_ADDR`
   (default `0.0.0.0`), `LISTEN_PORT` (`9109`), `LOG_LEVEL` (`INFO`),
   `COLLECTION_TIMEOUT_SECONDS` (`10`), `QUOTA_VOLUMES` (required), and
   `BTRFS_BINARY` (`/usr/local/sbin/btrfs`). Validate configuration at startup; report invalid
   or missing required values.
5. Bound simultaneous scrapes and process execution. The collection deadline
   includes waiting for a concurrency slot, discovery, all per-share work,
   and process termination. Use a collection context with a single deadline;
   a `promhttp` response timeout alone does not cancel collector work. Leave
   time before vmagent's 15-second deadline to serialize the response.
   Terminate timed-out child processes, cap command output, avoid shell
   interpolation, and keep scrape results independent.
   Log sanitized errors and counts; do not log complete source output or
   host paths containing share names.
6. Use a multi-stage build and a minimal runtime image containing only the
   exporter and dependencies required by the chosen backend. If the HTTPS
   fallback is used, include a CA trust store and test DNS and TLS in the
   runtime image. Run with a read-only root filesystem where the
   validated source permits it, no published host port, no Docker socket,
   no host PID namespace, `no-new-privileges`, and dropped capabilities
   except those proven necessary. Start non-root if feasible; document
   explicitly if root or additional privileges are necessary. If a DSM
   dependency needs writable paths or broader mounts, treat that as a
   design/security decision, not an invisible exception.
7. Document the integration and rollout below. Do not modify the separate
   monitoring repository or the running NAS.
8. Add the planned MIT license, CI for formatting, vetting, tests, and an
   image build, and Dependabot for Go modules, Docker, and GitHub Actions.
   Add a multi-architecture GHCR release workflow if straightforward; do
   not publish an image or create a release without a separate user
   instruction.

## Portainer and vmagent rollout

After the standalone image passes the NAS checks, document a service named
`synology-share-quota-exporter` on the existing `vmagent-net` Compose
network, using a pinned image tag rather than `latest`. Include a Compose
example with the validated user, mounts, environment, and capabilities.
Do not publish port `9109` on the host. Compose can prefix a network's
actual Docker name; check that name when running an ad hoc smoke test.

Add this job under `scrape_configs`. Leave existing jobs and vmagent's
external labels unchanged; the exporter does not set them.

```yaml
- job_name: synology-share-quota
  scrape_interval: 60s
  scrape_timeout: 15s
  static_configs:
    - targets: ['synology-share-quota-exporter:9109']
```

Update the configuration file mounted by vmagent on the NAS, not just its
repository copy. Reload or redeploy vmagent, then check `/metrics` from the
same Docker network, confirm the target is `UP` on vmagent's `/targets`
page, and inspect `{job="synology-share-quota"}` in Grafana Explore.
Check `collection_success` separately from `up`. If the target is up but
shares are missing, compare the discovered inventory against DSM and check
the sanitized collection diagnostics.

## Tests and release gates

Automated tests must run without a live NAS using invented, anonymized
fixtures. Cover:

- Discovery across multiple volumes, names with spaces and Unicode, empty
  inventories, duplicates, malformed and incomplete responses, and any
  applicable pagination or total mismatch.
- Limited and unlimited shares, decimal conversion and rounding for verified
  units, missing/partial fields, invalid numbers, unsupported status or
  ambiguous qgroups, and nonzero command exit codes.
- Exact Prometheus names, labels and format; absence of the limit for an
  unlimited share; partial success and failure gauges; no stale metrics after
  errors or timeouts.
- Whole-collection deadline including slot acquisition, bounded concurrent
  scrapes, child-process cancellation, bounded output, and race-free state.
- Invalid configuration, safe argument handling, sanitized errors, and
  privilege/mount assumptions in the documented deployment.

Require empty output from `gofmt -l .`, pass `go vet ./...` and
`go test -race ./...` in CI with a supported C toolchain, and build and run
the container. Verify both image architectures if shipping both. A fixture
cannot establish real DSM compatibility.
Before release, test the selected image on the NAS, compare every applicable
quota representation against the GUI, verify complete discovery and partial
failure behavior, and confirm the vmagent target and resulting series. Check
unlimited shares on both volumes and a limited share on the second volume
when one exists; do not create or alter quotas merely to run a test.

If a needed DSM behavior, quota representation, or security boundary remains
unverified, document the limitation and withhold affected values or the
release rather than presenting assumptions as tested support.

## References

- [Btrfs qgroup documentation](https://btrfs.readthedocs.io/en/latest/btrfs-qgroup.html)
- [Unofficial DSM local API notes](https://github.com/akari-sora/synology-nas-cli/blob/main/docs/DSM-API-NOTES.md)
- [Unofficial DSM share API notes](https://github.com/iamjairo/SYNO-synology-dsm-api/blob/master/docs/api-reference/dsm-core/shares.md)
