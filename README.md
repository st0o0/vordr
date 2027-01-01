# vörðr

[![Release](https://img.shields.io/github/v/release/st0o0/vordr?sort=semver&style=flat-square)](https://github.com/st0o0/vordr/releases)
[![GHCR](https://img.shields.io/badge/ghcr.io-st0o0%2Fvordr-2496ED?style=flat-square&logo=docker&logoColor=white)](https://github.com/st0o0/vordr/pkgs/container/vordr)
[![License: MIT](https://img.shields.io/badge/License-MIT-green.svg?style=flat-square)](LICENSE)

Lightweight CVE scanner for homelab Docker stacks. Watches running containers via the Docker API, scans images with a bundled Trivy CLI, and exposes vulnerability metrics via a Prometheus endpoint.

```yaml
services:
  vordr:
    image: ghcr.io/st0o0/vordr:latest
    restart: unless-stopped
    environment:
      VORDR_SCAN_INTERVAL: 6h
      VORDR_SCAN_WORKERS: 3
    ports:
      - "9550:9550"
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock:ro
      - trivy-cache:/var/cache/trivy

volumes:
  trivy-cache:
```

### Upgrading `vordr-server`

`vordr-server` runs as the non-root user `65532:65532` and keeps its vulnerability
DB in `/var/cache/trivy` (was `/root/.cache/trivy`). Mount a new volume at that
path: a volume written by an earlier version belongs to root and is not writable
for the server. The DB is downloaded again on the first start.

The `vordr` image itself still runs as root and needs no change.

## Features

- **Container discovery** - lists running containers on startup and watches Docker events for start/stop in real time
- **Bundled Trivy** - single container image (~200 MB), no sidecar needed; vulnerability DB cached on a volume
- **Prometheus metrics** - per-image vulnerability counts by severity, scan status, timing, container-to-image mapping, and Trivy DB age (local DB in standalone mode, the Trivy server's DB in server mode)
- **CVE search** - optional per-finding metric (`VORDR_VULN_INFO_METRICS`) that makes every vulnerability ID and package searchable in Grafana across all scraped instances
- **`/details` endpoint** - JSON API with per-image CVE lists including package, installed version, fix version, and severity
- **Image exclusion** - glob patterns to skip known-noisy base images
- **Delta detection** - on rescan, only newly appeared CVEs are logged; severity threshold controls what is alert-worthy
- **Retry backoff** - failed scans are retried with exponential backoff (30 s to 15 min) per image, so many failing images recover together instead of one after another
- **Restart-aware** - a container restart with an unchanged image reuses the last result (kept for one scan interval); a new image behind the same tag is rescanned
- **Staggered startup** - discovered images are queued with a configurable gap to avoid overwhelming Trivy on cold start
- **Grafana dashboard** - importable JSON dashboard with stat panels, severity charts, per-image table, and DB age gauge

## Configuration

All via environment variables:

| Variable | Default | Description |
|----------|---------|-------------|
| `VORDR_TRIVY_CACHE_DIR` | `/var/cache/trivy` | Trivy vulnerability DB cache directory |
| `VORDR_TRIVY_TIMEOUT` | `5m` | Timeout per Trivy scan |
| `VORDR_SCAN_INTERVAL` | `6h` | Periodic rescan interval |
| `VORDR_SCAN_WORKERS` | `3` | Parallel scan workers |
| `VORDR_SCAN_STAGGER` | `30s` | Gap between scans at startup |
| `VORDR_LISTEN_ADDR` | `:9550` | HTTP listen address (metrics, health, details) |
| `VORDR_LOG_LEVEL` | `info` | Log level (`debug`, `info`, `warn`, `error`) |
| `VORDR_LOG_FORMAT` | `text` | Log format (`text`, `json`) |
| `VORDR_EXCLUDE_IMAGES` | _(empty)_ | Comma-separated glob patterns to skip (e.g. `aquasec/trivy:*,*devcontainer*`) |
| `VORDR_ALERT_SEVERITY` | `HIGH` | Minimum severity for delta-detection alerts |
| `VORDR_RETRY_MAX_BACKOFF` | `15m` | Maximum retry backoff for failed scans |
| `VORDR_VULN_INFO_METRICS` | `false` | Emit one `vordr_vulnerability_info` series per finding (see [Per-finding metric](#per-finding-metric)) |

## How it works

```
Docker API ──▶ Watcher ──┐
                          ├──▶ scanCh ──▶ WorkerPool ──▶ Store
             Scheduler ──┘       ▲              │          │
                                 │              ▼          ▼
             RetryQueue ─────────┘         Trivy CLI   /metrics
                (backoff)                              /details
                                                       /healthz
```

1. **Watcher** lists all running containers on startup and subscribes to Docker events. The initial images are queued for scanning with staggered timing; the event subscription starts right after the listing (with a replay of events since just before it), so containers that start or stop during the stagger are not missed. New images are queued for scanning as they appear.
2. **WorkerPool** (N goroutines) reads from the scan channel, calls `trivy image --format json`, and updates the Store with results.
3. **Scheduler** re-queues all known images at the configured interval so newly disclosed CVEs are caught.
4. **RetryQueue** re-queues failed scans with exponential backoff, one independent deadline per image.
5. **Store** holds thread-safe image state (sync.RWMutex) and serves snapshots to the metrics collector and /details handler. Images without a running container are not reported, but their last result is kept for one scan interval.
6. **Metrics collector** generates Prometheus metrics on each scrape from the Store snapshot. The last successful result of an image stays visible while it is rescanned or a rescan failed.

## Known limitations

- **Java DB is not refreshed in standalone mode.** vordr downloads Trivy's Java
  index database once, on the first scan of an image that contains JAR files, and
  then passes `--skip-java-db-update` on every scan. The main vulnerability DB is
  not affected and keeps updating. The Java DB only maps JAR files to Maven
  coordinates, so an old copy can miss recently published Java libraries. To
  refresh it, delete the `java-db` folder in the cache volume (or the whole
  volume) and restart; server mode is not affected.
- **Several Java images on a fresh cache** can each start their own Java DB
  download when `VORDR_SCAN_WORKERS` is greater than 1. A scan that fails because
  of it is retried by the retry queue.

## Endpoints

| Path | Description |
|------|-------------|
| `GET /metrics` | Prometheus metrics (text format) |
| `GET /healthz` | JSON health check (`{"status":"ok"}`) |
| `GET /details` | JSON array of all images with CVE details |
| `GET /details?image=nginx:latest` | Filtered to a single image |

## Metrics

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `vordr_image_scan_status` | gauge | `image`, `tag` | Scan state (0=pending, 1=scanning, 2=scanned, 3=error) |
| `vordr_vulnerability_count` | gauge | `image`, `tag`, `severity` | Vulnerability count by severity |
| `vordr_fixable_count` | gauge | `image`, `tag`, `severity` | Fixable vulnerability count by severity |
| `vordr_vulnerability_info` | gauge | `image`, `tag`, `vuln_id`, `package`, `installed_version`, `fixed_version`, `severity` | One series per distinct finding (value 1), only with `VORDR_VULN_INFO_METRICS=true` |
| `vordr_scan_timestamp_seconds` | gauge | `image`, `tag` | Unix timestamp of last scan |
| `vordr_scan_duration_seconds` | gauge | `image`, `tag` | Duration of last scan in seconds |
| `vordr_container_image_info` | gauge | `container`, `image`, `tag` | Container-to-image mapping (value 1) |
| `vordr_images_discovered` | gauge | | Total tracked images |
| `vordr_images_scanned` | gauge | | Successfully scanned images |
| `vordr_images_pending` | gauge | | Images awaiting scan |
| `vordr_images_errors` | gauge | | Images in error state |
| `vordr_scan_workers_active` | gauge | | Currently active scan workers |
| `vordr_scan_queue_length` | gauge | | Current scan queue length |
| `vordr_trivy_db_updated_timestamp_seconds` | gauge | | Unix timestamp of last Trivy DB update (in server mode read from the server's `/version` endpoint) |

The count, fixable, and scan timing series of an image keep the values of its last successful scan while the image is being rescanned (`vordr_image_scan_status` 1) or a rescan failed (3). `vordr_scan_timestamp_seconds` shows how old such a kept result is. An image whose content changed behind an unchanged tag reports nothing until the new content has been scanned.

### Per-finding metric

`VORDR_VULN_INFO_METRICS=true` adds `vordr_vulnerability_info`: one series with value 1 per finding, for all severities, so a central Grafana can answer which images are affected by a given vulnerability or package. `fixed_version` is empty when there is no fix, which makes `fixed_version!=""` a filter for fixable findings. It is off by default because it multiplies the number of series:

- **Series count** equals the number of distinct findings. Large images have thousands of them. A dev stack with five images produced 9,168 series: a 2.4 MB `/metrics` response (54 KB with gzip) that Prometheus scraped in 0.03 to 0.04 seconds, at roughly 180 bytes per series for image names of usual length.
- **Churn**: every image update replaces all series of that image, because `tag` and `installed_version` change. The old series stay in the index of the time series database until its retention ends.
- **Query limits**: a query that selects the metric without any label filter touches every series. Filter by `vuln_id`, `package`, or `severity`, as the shipped dashboard does.
- **Deduplication**: Trivy reports a finding once per target, so an image with several binaries can list the same finding repeatedly. `vordr_vulnerability_info` carries it once, while `vordr_vulnerability_count` counts every report. The number of info series of an image can therefore be lower than the sum of its counts.

## Image

- **Registry:** `ghcr.io/st0o0/vordr`
- **Tags:** semantic version (`1.0.0`), `latest`
- **Architectures:** `linux/amd64`

## Grafana dashboard

Import `grafana/vordr-dashboard.json` into Grafana. It includes stat panels, severity bar charts, a per-image CVE table, a CVE search row, Trivy DB age gauge, and scan duration history. Select your Prometheus datasource on import.

The "CVE Search" row needs `VORDR_VULN_INFO_METRICS=true` and stays empty without it. Search by part of a vulnerability ID or package name (case is ignored), filter by severity and by "fixable only". With both text fields empty the table only lists the selected severities, `CRITICAL` by default.

## Development

```bash
go build -o vordr ./cmd/vordr
go test ./...
go vet ./...
golangci-lint run
docker build -t vordr:ci .
```

Commits follow [Conventional Commits](https://www.conventionalcommits.org/); releases and the GHCR image are cut automatically by release-please. See [CONTRIBUTING.md](CONTRIBUTING.md) for full development guidelines.

## License

MIT (see [LICENSE](LICENSE)). vordr is a pure-Go static binary; the built image bundles the Trivy scanner binary (Apache-2.0). Its Go module dependencies are permissively licensed (MIT/Apache-2.0/BSD); see [NOTICE](NOTICE).
