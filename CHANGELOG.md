# Changelog

## [1.1.0] - 2026-12-28

### Added

- Search, grouping, multi-select and estimated totals for storage and cleanup.
- Smart clean with a 30-day review window and separate confirmation for every detached volume, regardless of age.
- Live dashboard, TCP listener monitoring, process memory ranking, container metrics and streaming logs.
- Compose project controls and an on-demand update check.
- Interactive macOS dashboard, container controls, logs and TCP listener termination with confirmation.
- Direct Docker start, stop, restart and logs commands and a status port filter.
- Selective interactive cleanup, Docker prune totals, NO_COLOR and --color.
- Homebrew cask generation and a Docker integration test in CI.

### Fixed

- Apply age and label filters to inspected metadata during cleanup previews.
- Skip cache when excluding labels and reject explicit incompatible cache requests.
- Include volume sizes from nested Docker disk usage output.
- Account for APFS shared disk usage and list status in help.

## [1.0.0] - 2026-10-15

### Added

- Added stable Docker list and top filters.
- Added age and label filters for cleanup planning.
- Added versioned JSON envelopes and schemas.
- Added stable automation exit codes and `--quiet`.
- Added release smoke tests for macOS `amd64` and `arm64` artifacts.

### Changed

- Froze the macOS CLI command and flag contract.
- Installer validates release version before atomic replacement.
- Cleanup previews expose the same filters used by apply operations.

### Migration

- Automation should consume `--json` and `CLI_COMPATIBILITY.md`.
- Linux and Windows remain unsupported.

## [0.5.0] - 2026-10-15

### Added

- Added a simplified Docker interface with `docker`, `docker --list`, and `docker --top` modes.
- Added mandatory colored human-readable terminal output.
- Added health indicators and usage bars to `status`.
- Added JSON output for automation.
- Added installer and uninstaller validation to CI.

### Changed

- Reduced the public command surface to `devsentry`, `docker`, `clean`, and `version`.
- Kept detailed status and Docker commands available as advanced commands.
- Improved cleanup, Docker summaries, top resource listings, and container tables.
- Release checks now run tests, vet, and GoReleaser validation before publishing.

### Fixed

- Kept cleanup previews aligned with the exact apply command.
- Handled macOS environments with no listening ports.
- Added bounded execution time for macOS status collection.
