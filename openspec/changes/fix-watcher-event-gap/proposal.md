## Why

The watcher starts its Docker event subscription only after the whole staggered initial queue has been sent. With the default stagger of 30s and N images that is about (N-1)*30s (10 minutes for 20 images) in which container `start` and `die` events are lost. A container started in that window is never discovered until Vordr restarts, and a container that died stays tracked. This was observed in practice: a container started about half a second after Vordr was missing from the results.

## What Changes

- Subscribe to Docker container events right after the initial listing, not after the staggered queueing
- Open the event stream with a `since` timestamp taken just before the listing, so Docker replays events from the gap between listing and subscribing
- Run the staggered queueing of the initial images in its own goroutine; it stops on context cancellation and `Run` waits for it before returning
- Keep the stagger between the initial scans unchanged

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `container-discovery`: the event subscription covers the initial staggered queueing, and events replayed for containers that are already known are harmless

## Impact

- **Code**: `internal/watcher/watcher.go` and its tests
- **Behaviour**: containers that start or stop while the initial images are still being queued are handled immediately. No metric, config variable or API changes
- **Docs**: README ("How it works") and the E2E test plan (one new step)
