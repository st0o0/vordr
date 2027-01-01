## 1. Watcher

- [x] 1.1 Take a timestamp before `ContainerList` and pass it as `Since` to the event stream
- [x] 1.2 Move the staggered initial queueing into a goroutine with its own cancelable context
- [x] 1.3 Enter the event loop right after the listing; cancel and wait for the goroutine on every exit path

## 2. Tests

- [x] 2.1 Start event during the initial stagger is handled before the stagger ends
- [x] 2.2 Event stream is opened with the `since` option
- [x] 2.3 Die event for an initial container during the stagger removes it and the image is not scanned
- [x] 2.4 Replayed start for an initial container queues no duplicate
- [x] 2.5 Shutdown and stream error during the stagger return promptly

## 3. Docs

- [x] 3.1 Update README ("How it works")
- [x] 3.2 Add an E2E step to the test plan

## 4. Verification

- [x] 4.1 `go build`, `go vet`, `go test`, `golangci-lint run`
- [x] 4.2 End-to-end check with a long stagger: container started and stopped during the stagger
