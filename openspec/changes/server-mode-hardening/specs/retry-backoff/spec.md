## ADDED Requirements

### Requirement: Independent retry timers
Each failed image SHALL be requeued once its own backoff has elapsed, regardless of how many other images are waiting for a retry.

#### Scenario: Many images fail together
- **WHEN** 30 images fail at the same time with a backoff of 30 seconds each
- **THEN** all 30 images SHALL be requeued about 30 seconds later
- **AND** no image SHALL wait for the backoff of another image

#### Scenario: Different backoffs
- **WHEN** image A is waiting with a 15 minute backoff and image B fails with a 30 second backoff
- **THEN** image B SHALL be requeued after 30 seconds, before image A

### Requirement: One pending retry per image
The retry queue SHALL hold at most one pending retry per image and SHALL NOT drop retries because of a fixed queue size.

#### Scenario: Failure while a retry is pending
- **WHEN** an image fails again while a retry for it is already pending
- **THEN** the backoff SHALL escalate and the single pending retry SHALL be rescheduled to the new deadline

#### Scenario: More failing images than the former buffer size
- **WHEN** more than 100 images are waiting for a retry
- **THEN** every one of them SHALL still be requeued
