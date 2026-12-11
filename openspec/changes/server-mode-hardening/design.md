## Context

Vordr v0.1.0 was tested as a single instance. The first real deployment runs five instances, all with `VORDR_TRIVY_SERVER_URL` set. Three behaviours do not hold up there:

- `DBChecker` is constructed with `enabled = (serverURL == "")`, so the DB age metric never exists in server mode. A hub whose DB download silently fails goes unnoticed.
- `retry.Queue.Run` takes one item from a channel, sleeps its full backoff, and only then looks at the next item. With 30 failed images at the 15m cap, one retry round takes 7.5 hours; the 6h scheduler is the effective recovery bound.
- `store.Remove` deletes an image entry when its last container dies, and `store.Add` then reports the image as new on the following start event. Every container restart costs a scan, drops the previous CVE set (so delta detection never fires across restarts), and a crash-looping container produces a scan per restart.

Verified against `aquasec/trivy:0.76.2` (the version bundled in v0.1.0): `trivy server` answers `GET /version` with `{"Version":"...","VulnerabilityDB":{"Version":2,"NextUpdate":"...","UpdatedAt":"...","DownloadedAt":"..."}}`, the same shape `trivy version --format json` prints and `versionOutput` already parses.

## Goals / Non-Goals

**Goals:**
- DB age observable in server mode without new configuration
- Retry latency per image independent of how many other images are failing
- A container restart with an unchanged image costs no scan and loses no state

**Non-Goals:**
- Persisting the store across Vordr restarts (still in-memory, still a full rescan on startup)
- Staggering the scheduled rescan
- Cleaning up Trivy temp files after a killed scan
- Running as non-root or behind a Docker socket proxy
- Changing metric names or the `/details` format

## Decisions

### D1: Server mode asks the Trivy server for `/version`

`DBChecker` gets the server URL. When it is set, `check` does an HTTP GET on `<serverURL>/version` (10s timeout) and decodes the body into the existing `versionOutput`. When it is empty, the `trivy version` subprocess path is unchanged. The `enabled` flag is removed.

**Why**: The endpoint exists, is cheap, needs no subprocess, and reports the DB the scans are actually answered from. On failure the last known timestamp is kept, so a dead or stuck server shows up as growing DB age rather than a vanishing metric.

**Alternative considered**: `trivy version --server`. Rejected: the CLI has no such option; `trivy version` only reads the local cache.

**Token**: Trivy reads `TRIVY_TOKEN` / `TRIVY_TOKEN_HEADER` from the environment on both sides, and the scan subprocess inherits them. The DB check sends the same header (default `Trivy-Token`) when `TRIVY_TOKEN` is set, so enabling a token later does not break the metric. These are Trivy's variables, not a new Vordr setting.

**Failed checks retry early**: A failed check is repeated after one minute, doubling up to the regular 30 minute interval, and returns to the regular interval after a success. Found during verification: a Trivy server that is still downloading its DB refuses connections, so with a fixed ticker the startup check failed and the metric stayed absent for 30 minutes. The backoff keeps a permanently failing check (for example a server without `/version`) from logging an error every minute. This applies to standalone mode as well, where the local DB does not exist before the first scan.

### D2: Retry queue keeps a deadline per image

The channel of `retryItem` is replaced by a map `key -> {ref, due}` guarded by the existing mutex, plus a one-slot wake channel. `Run` sleeps until the earliest deadline (or a wake-up), then sends every due ref to the scan channel. `Add` escalates the backoff as before and sets `due = now + backoff`, replacing any pending entry for the same key.

**Why**: Deadlines are independent, so 30 images that failed together are all retried about 30 seconds later. One goroutine and one timer keep shutdown trivial. The map is bounded by the number of tracked images, so the 100-item buffer and its drop path go away.

**Alternative considered**: `time.AfterFunc` per item. Rejected: each callback would need the run context to send on a blocking channel, and `Add` can be called before `Run` has started.

Sending to the scan channel still blocks while all workers are busy; that only delays delivery, it no longer adds up.

### D3: Orphaned entries are kept, hidden, and reused

When the last container of an image is removed, the entry stays in the map with `orphanedAt` set. Orphans are excluded from `Snapshot()` and `Images()`, so metrics, `/details` and the scheduler behave as if the image were gone. `Add` on an orphan re-attaches the container:

- same image ID and status `Scanned` or `Scanning`: return `false` (no scan), results and previous CVE IDs are back
- status `Pending` or `Error`: set `Pending`, return `true`, because the queued scan may have been skipped while the entry was orphaned
- orphan older than the retention: treated as a new image

Retention equals the scan interval, passed in from `main`. Expired orphans are purged lazily inside `Add` and `Remove`; no extra goroutine.

**Why**: Reporting only images with running containers stays true. Bounding retention by the scan interval keeps the freshness guarantee unchanged: a reused result is never older than a result the scheduler would have left in place anyway.

**Alternative considered**: keep orphans visible in metrics for a grace period. Rejected: every image update would show the old and the new tag side by side for the grace period and inflate dashboard totals.

`SetScanning` returns `false` for orphans so retries and stale queue items do not scan images nobody runs. `UpdateResult` and `SetError` still apply to orphans, so a scan that finishes after the container died is not wasted.

### D4: Image ID change behind the same tag triggers a rescan

`Add` compares the incoming `ImageID` with the stored one. If both are non-empty and differ, the stored ref takes the new ID, status becomes `Pending`, and `Add` returns `true`. The previous vulnerability list is kept until the new result arrives, so delta detection reports CVEs introduced by the update.

**Why**: Today a retagged image (`latest`, or a digest bump under the same tag) keeps the old ID as scan target while a second container still uses the tag. With D3 the same check is needed anyway to decide whether an orphan can be reused.

An empty ID on either side (inspect failed) counts as unchanged.

## Risks / Trade-offs

- **[`/version` missing on an old or foreign Trivy server]** The check logs an error every 30 minutes and the metric stays absent, which is the v0.1.0 behaviour. No mitigation needed; both images are released together.
- **[Stale result reuse]** A reused result can be up to one scan interval old. Same bound as for any image between two scheduled rescans.
- **[Memory]** Orphans hold their vulnerability lists until purged. Bounded by images seen within one scan interval; purging runs on every container event.
- **[Metrics still flap for a crash-looping container]** Orphans are hidden, so the series disappears while the container is down. This reflects reality and no longer costs a scan per restart.
- **[Retry burst]** All images that failed together are retried together, limited by the worker count. That is the intended behaviour after a server outage.
