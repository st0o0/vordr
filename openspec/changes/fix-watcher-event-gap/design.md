## Context

`Watcher.Run` lists the containers, registers them in the store, sends the unique images to the scan channel with `VORDR_SCAN_STAGGER` between sends, and only then calls `watch`, which opens the event stream. The blocking queue loop can take minutes, and Docker does not buffer events for a client that is not subscribed. Everything that happens in that time is lost.

## Goals / Non-Goals

**Goals:**

- No container start or die between the initial listing and the end of the initial queueing is lost
- Keep the stagger between initial scans (it protects Trivy on a cold start)
- No goroutine outlives `Run`

**Non-Goals:**

- Reconnecting the event stream after an error (see Risks)
- Changing the store, the worker pool or `main.go`

## Decisions

### Subscribe right after the listing, queue in a goroutine

`Run` starts the staggered queueing in a goroutine and enters the event loop immediately. Events are handled while the initial images are still being queued. Both the goroutine and `handleEvent` send on the same channel, which is safe.

`Run` derives a child context for the goroutine and, on every exit path of the event loop (context cancelled or stream error), cancels it and waits for the goroutine. Without the child context a stream error would leave the goroutine blocked on its stagger or on a full channel.

Alternative: open the stream before the queueing and drain it in a second goroutine. Rejected: two goroutines touching the same handler and a harder shutdown story for no gain.

### Replay with `since`

The Docker daemon replays events from `since` on subscription. `Run` takes a timestamp before `ContainerList` and passes it as `client.EventsListOptions.Since`. The client in use (`github.com/moby/moby/client` v0.6.4) declares `Since` as a string; Docker accepts unix seconds with a nanosecond fraction, so the value is formatted as `<sec>.<nanos>` with nine fraction digits. The timestamp comes before the listing, so an event between the two is either in the listing, replayed, or both.

### Replayed events are harmless

- A container that started before the listing and is also replayed as `start`: `store.Add` for the same container name and image returns false, so nothing is queued twice.
- A container that died between the timestamp and the listing: it is not in the listing; the replayed `start` adds it (inspect of the dead container fails, the ImageID stays empty), the replayed `die` removes it again. Order is preserved by the stream.
- A container restarted in the gap: replay yields `die` then `start`, the end state matches the running container.
- A container from the initial listing that dies before its stagger turn: `store.Remove` orphans the image. The queued reference still reaches the worker pool, where `store.SetScanning` returns false for an orphaned entry and the scan is skipped. `store.UpdateResult` is never reached for it. If the container starts again before the scan, `store.Add` re-queues an entry that never got a result.

## Risks / Trade-offs

- [A `die` replayed for a container that was already running at listing time, followed by its `start`] -> The final state is correct because both events are replayed in order.
- [Event stream error ends `Run`] -> Unchanged: `main.go` runs the watcher in an errgroup, so a stream error (for example a Docker daemon restart) ends the whole process. With the new subscription point the stream is open earlier, so this can now also happen during the initial queueing; the process exits instead of silently running blind, and the restart policy of the container recovers. Reconnect logic is left for a separate change.
- [Events for a container can be handled concurrently with the queueing] -> All shared state is in the mutex-protected store; the channel is safe for several senders.

## Migration Plan

No configuration or data migration. Roll back by reverting the change.
