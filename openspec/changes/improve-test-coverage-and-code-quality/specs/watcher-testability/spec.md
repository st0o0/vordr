## ADDED Requirements

### Requirement: Watcher accepts a narrow Docker client interface

The watcher package SHALL define a `DockerClient` interface with exactly three methods: `ContainerList`, `Events`, and `ContainerInspect`. The `Watcher` struct SHALL accept this interface instead of `client.APIClient`. Docker's `*client.Client` SHALL satisfy the interface.

#### Scenario: Production code uses Docker client

- **WHEN** `cmd/vordr` constructs a watcher with `*client.Client`
- **THEN** the Docker client SHALL satisfy the `DockerClient` interface without adapter code

### Requirement: Watcher initial container discovery is testable

The watcher SHALL discover running containers via `ContainerList` at startup and send their image references to the scan channel.

#### Scenario: Initial listing sends images to scan channel

- **WHEN** the watcher starts with 3 running containers
- **THEN** all 3 image references SHALL be sent to the scan channel

#### Scenario: Excluded images are skipped during initial listing

- **WHEN** a container matches the exclusion filter (by label or name)
- **THEN** its image reference SHALL NOT be sent to the scan channel

### Requirement: Watcher event handling is testable

The watcher SHALL handle Docker events (start, die) and route them to the appropriate action.

#### Scenario: Start event discovers new image

- **WHEN** a Docker `start` event arrives for a container with a previously unseen image
- **THEN** the image reference SHALL be sent to the scan channel

#### Scenario: Start event for known image is deduplicated

- **WHEN** a Docker `start` event arrives for a container whose image is already tracked
- **THEN** the image reference SHALL NOT be re-sent to the scan channel

#### Scenario: Die event removes container from tracking

- **WHEN** a Docker `die` event arrives for a tracked container
- **THEN** the container SHALL be removed from the watcher's internal state

#### Scenario: Event stream error propagates

- **WHEN** the Docker event stream returns an error
- **THEN** `Run()` SHALL return the error

#### Scenario: Context cancellation exits cleanly

- **WHEN** the context is cancelled during event watching
- **THEN** `Run()` SHALL return without error and without goroutine leaks
