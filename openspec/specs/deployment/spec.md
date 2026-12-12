## Purpose

Docker Compose deployment configuration for vordr.
## Requirements
### Requirement: Docker Compose for local development
The project SHALL include a docker-compose.yml that runs vordr as a single container with the Trivy binary bundled.

#### Scenario: Compose up
- **WHEN** running `docker compose up`
- **THEN** a single vordr container SHALL start with Docker socket and trivy-cache volume mounted

#### Scenario: Trivy cache persistence
- **WHEN** the container is restarted
- **THEN** the Trivy vulnerability database SHALL be preserved via a named volume at VORDR_TRIVY_CACHE_DIR

#### Scenario: Docker socket access
- **WHEN** vordr starts
- **THEN** it SHALL have read-only access to the Docker socket (`/var/run/docker.sock`)

#### Scenario: No Trivy sidecar
- **WHEN** inspecting the docker-compose.yml
- **THEN** there SHALL be only one service (vordr), no separate trivy server

### Requirement: Deployment documentation
The docker-compose files SHALL document server mode deployment as an option.

#### Scenario: Production compose documents server mode
- **WHEN** a user reads `docker-compose.yml`
- **THEN** comments explain how to add vordr-server and set VORDR_TRIVY_SERVER_URL

#### Scenario: Dev compose includes server mode
- **WHEN** `docker-compose.dev.yml` is used for development
- **THEN** a vordr-server service is defined for testing server mode
- **AND** vordr can be configured to use it via VORDR_TRIVY_SERVER_URL environment variable

### Requirement: Cache directory check
In standalone mode vordr SHALL verify at startup that it can write to `VORDR_TRIVY_CACHE_DIR` and SHALL exit with a specific error when it cannot. In server mode the local cache is not used and SHALL NOT be checked.

#### Scenario: Cache directory not writable in standalone mode
- **WHEN** the container starts in standalone mode with a cache directory that the container user cannot write to
- **THEN** vordr SHALL exit non-zero before scanning
- **AND** the error SHALL state that the cache directory is not usable

#### Scenario: Cache directory is not checked in server mode
- **WHEN** the container starts with `VORDR_TRIVY_SERVER_URL` set and a cache directory that the container user cannot write to
- **THEN** vordr SHALL start and scan through the server

### Requirement: Root image with stated reason
The vordr image SHALL run as root so that the mounted Docker socket is usable on any host without a per-host group id, and the suppression of the root-user finding in `.trivyignore` SHALL state that reason.

#### Scenario: Default deployment
- **WHEN** the container starts with the Docker socket and a cache volume mounted and no further settings
- **THEN** images of running containers SHALL be scanned successfully

#### Scenario: Socket not accessible
- **WHEN** vordr stops with a permission error on the Docker socket
- **THEN** vordr SHALL log a hint that a non-root container user needs the socket's group via `group_add`
- **AND** vordr SHALL exit non-zero
