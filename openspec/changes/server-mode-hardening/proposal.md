## Why

Reviewing the planned homelab rollout (five hosts, all in server mode) against the code surfaced three defects that only show up in a multi-host server-mode deployment: Trivy DB age is invisible, recovery after a Trivy server outage takes hours instead of minutes, and every container restart throws away scan results and triggers a rescan. They should be fixed before the first real deployment pins a version.

## What Changes

- Report Trivy DB age in server mode by querying the Trivy server's `GET /version` endpoint, so `vordr_trivy_db_updated_timestamp_seconds` is emitted in both modes
- Replace the serial retry queue with independent per-image retry deadlines, so N failed images are retried after their own backoff instead of after the sum of all backoffs
- Deduplicate pending retries per image and drop the fixed 100-item retry buffer
- Keep scan results when the last container of an image stops, and reuse them when a container with the same image ID starts again within one scan interval
- Detect an image ID change behind an unchanged `image:tag` and rescan

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `trivy-db-monitoring`: DB freshness is checked in server mode too (via the server's `/version` endpoint) instead of being disabled
- `retry-backoff`: retries run on independent per-image timers, with at most one pending retry per image
- `image-state-store`: results are retained across container restarts and image ID changes trigger a rescan

## Impact

- **Code**: `internal/trivy/dbcheck.go`, `internal/retry/queue.go`, `internal/store/store.go`, `cmd/vordr/main.go`, plus tests
- **Metrics**: `vordr_trivy_db_updated_timestamp_seconds` now appears in server mode; no metric is renamed or removed
- **Behaviour**: an image without running containers is still not reported, but its last result is kept in memory for up to one scan interval
- **Network**: one extra HTTP GET to the Trivy server every 30 minutes in server mode
- **Config**: no new `VORDR_` variables; the DB check forwards Trivy's own `TRIVY_TOKEN` / `TRIVY_TOKEN_HEADER` if set
- **Docs**: README and E2E test plan mention the new server-mode DB age behaviour
