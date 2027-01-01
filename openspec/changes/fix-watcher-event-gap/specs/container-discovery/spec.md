## ADDED Requirements

### Requirement: Event subscription during initial queueing
The watcher SHALL subscribe to container `start` and `die` events right after the initial container listing, while the initial images are still being queued for scanning, and SHALL NOT wait for the staggered queueing to finish. The subscription SHALL ask Docker to replay events since a timestamp taken before the listing.

#### Scenario: Container starts during the initial stagger
- **WHEN** a container starts while the initial images are still being queued
- **THEN** its image SHALL be added to the store and queued for scanning without waiting for the initial queue to finish

#### Scenario: Container stops during the initial stagger
- **WHEN** a container from the initial listing stops before its image has been queued
- **THEN** it SHALL be removed from the store immediately
- **AND** a scan already queued for an image without running containers SHALL be skipped by the worker pool

#### Scenario: Event between listing and subscription
- **WHEN** a container starts or stops after the timestamp taken before the listing but before the subscription is active
- **THEN** the event SHALL be replayed by Docker and handled

#### Scenario: Replayed event for a known container
- **WHEN** a replayed `start` event names a container and image that are already in the store
- **THEN** no additional scan SHALL be queued

### Requirement: Initial queueing stagger and shutdown
The watcher SHALL keep the configured stagger between the initial scans. The queueing of the initial images SHALL stop when the context is cancelled or the event stream fails, and the watcher SHALL NOT return before that queueing has stopped.

#### Scenario: Shutdown during the initial stagger
- **WHEN** the context is cancelled while the initial images are being queued
- **THEN** the watcher SHALL return promptly without leaving the queueing running
