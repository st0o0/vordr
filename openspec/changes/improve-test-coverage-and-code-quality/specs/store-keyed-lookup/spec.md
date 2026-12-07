## ADDED Requirements

### Requirement: Store supports O(1) keyed lookup

The store SHALL provide a `Get(key string) (ScanResult, bool)` method that returns the scan result for a given image key in O(1) time using the existing internal map.

#### Scenario: Get existing key

- **WHEN** `Get` is called with a key that exists in the store
- **THEN** it SHALL return the corresponding `ScanResult` and `true`

#### Scenario: Get missing key

- **WHEN** `Get` is called with a key that does not exist in the store
- **THEN** it SHALL return a zero-value `ScanResult` and `false`

#### Scenario: Get on empty store

- **WHEN** `Get` is called on an empty store
- **THEN** it SHALL return a zero-value `ScanResult` and `false`

### Requirement: Delta detection uses keyed lookup

The worker pool's delta-detection logic SHALL use `store.Get(key)` instead of iterating the full store snapshot to find a single image.

#### Scenario: Delta detection finds existing result

- **WHEN** the pool checks for new CVEs on a previously scanned image
- **THEN** it SHALL call `store.Get(key)` instead of iterating `store.Snapshot()`

#### Scenario: Delta detection for unknown image

- **WHEN** the pool checks for new CVEs on a never-scanned image
- **THEN** `store.Get(key)` SHALL return false and the pool SHALL treat all CVEs as new
