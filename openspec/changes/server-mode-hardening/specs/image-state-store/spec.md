## ADDED Requirements

### Requirement: Result retention across container restarts
When the last container of an image is removed, the store SHALL keep the image entry including its scan result and previous vulnerability IDs for one retention period (the scan interval). Retained entries SHALL NOT appear in `Snapshot()` or `Images()` and SHALL NOT be scanned.

#### Scenario: Container restarts with the same image
- **WHEN** the only container of a scanned image is removed and a container with the same image ID is added within the retention period
- **THEN** `Add` SHALL return false
- **AND** the previous scan result and previous vulnerability IDs SHALL be visible again without a new scan

#### Scenario: Image without containers is not reported
- **WHEN** the last container of an image has been removed
- **THEN** the image SHALL NOT appear in `Snapshot()` or `Images()`
- **AND** `SetScanning` for that image SHALL return false

#### Scenario: Retained entry never finished scanning
- **WHEN** a container is added for a retained entry whose status is pending or error
- **THEN** `Add` SHALL return true so the image is queued for scanning

#### Scenario: Retention expired
- **WHEN** a container is added for an image whose entry was retained longer than the retention period
- **THEN** the image SHALL be treated as new and `Add` SHALL return true

#### Scenario: Scan finishes after the container stopped
- **WHEN** a scan result arrives for a retained entry
- **THEN** the result SHALL be stored so it can be reused if the container comes back

### Requirement: Image ID change detection
The store SHALL detect when a container is added for a known `image:tag` with a different image ID.

#### Scenario: Same tag, new image ID
- **WHEN** `Add` is called for a known `image:tag` and both the stored and the new image ID are non-empty and differ
- **THEN** the stored image ID SHALL be replaced, the status SHALL become pending, and `Add` SHALL return true
- **AND** the previous vulnerabilities SHALL be kept until the new result arrives so delta detection covers the update

#### Scenario: Image ID unknown
- **WHEN** either the stored or the new image ID is empty
- **THEN** the image SHALL be treated as unchanged
