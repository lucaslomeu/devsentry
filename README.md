# devsentry

Inspect your Mac, manage containers and preview Docker cleanup in one terminal.

![Devsentry menu with sample system metrics and keyboard navigation](assets/menu.svg)

Run `devsentry` in a terminal. Use **↑ / ↓** or **j / k** to move, **Enter** to select,
**Esc** to go back, **r** to refresh the dashboard and **q** to quit.
When input or output is redirected, Devsentry prints quick actions and exits.

## Requirements

- macOS on Apple Silicon or Intel and Devsentry v1.1.0 or later for the interactive tools.
- Docker CLI connected to a running Docker daemon for Docker features.
  Smart clean uses Buildx for build cache.
- Go 1.25.6 or later only if building from source.

## Installation

Choose one installation method. The shell installer installs or updates
Devsentry to the latest release.

```bash
curl -fsSL https://raw.githubusercontent.com/lucaslomeu/devsentry/main/install.sh | sh
```

The installer detects Apple Silicon or Intel, verifies the release checksum, and
installs `devsentry` in `/usr/local/bin`. Administrator permission may be
requested when that directory is not writable.

To install without `sudo`, use a directory you own and put it first on
your shell's search path.

```bash
curl -fsSL https://raw.githubusercontent.com/lucaslomeu/devsentry/main/install.sh | \
  DEVSENTRY_INSTALL_DIR="$HOME/.local/bin" sh
export PATH="$HOME/.local/bin:$PATH"
```

Add the `export` line to your shell startup file (such as `~/.zshrc`) to
keep this setting in new terminals.

Set `DEVSENTRY_VERSION` to install a specific release in the default directory.

```bash
curl -fsSL https://raw.githubusercontent.com/lucaslomeu/devsentry/main/install.sh | \
  DEVSENTRY_VERSION=v1.1.0 sh
```

Check which executable your shell finds and verify its version.

```bash
command -v devsentry
devsentry version
devsentry --help
```

Inside a checkout, `./devsentry` runs the binary in the current directory.
It can differ from the installed `devsentry`. Check both versions if the
menu or a flag is missing.

Use the uninstall script to remove a shell installation from the default directory.

```bash
curl -fsSL https://raw.githubusercontent.com/lucaslomeu/devsentry/main/uninstall.sh | sh
```

For a custom directory, set `DEVSENTRY_INSTALL_DIR` in the same way as the installer.

Release binaries can also be downloaded manually from
[GitHub Releases](https://github.com/lucaslomeu/devsentry/releases).

### Homebrew

**macOS Gatekeeper may block v1.1.0 on first launch**, even if the cask
installs successfully. This release lacks an Apple Developer ID signature.
The shell installer above was tested on Apple Silicon.

Register the tap once, install the cask and check that the binary starts.

```bash
brew tap lucaslomeu/devsentry https://github.com/lucaslomeu/devsentry.git
brew install --cask lucaslomeu/devsentry/devsentry
"$(brew --prefix)/bin/devsentry" version
```

Use `brew upgrade --cask lucaslomeu/devsentry/devsentry` for later versions.
To remove the cask, run `brew uninstall --cask lucaslomeu/devsentry/devsentry`.

## Development

Build and run from the repository root. Local builds show `dev` as the version.

```bash
go build -o devsentry .
./devsentry --color
```

You can also run directly from source.

```bash
go run .
```

Run `go test ./...` and `go vet ./...`. For a real Docker integration test, run
`sh tests/docker_test.sh ./devsentry` after building. It creates a temporary
Alpine container, exercises its lifecycle, checks previews and removes it.
With Alpine 3.22 available locally, run
`DEVSENTRY_INTEGRATION=1 go test -count=1 -run TestDockerIsolatedRemoval ./internal/clean`
to test Compose labels, logs, removal guards and disposal of a temporary
image, container and volume. Neither test runs a global prune.

## Commands

| Command | Description |
| --- | --- |
| `devsentry` | Open the interactive dashboard, or print quick actions outside a terminal. |
| `devsentry --color` | Enable colors even when `NO_COLOR` is set. |
| `devsentry --version` | Show the CLI version. |
| `devsentry version` | Show the CLI version. |
| `devsentry docker` | Show a Docker overview. |
| `devsentry docker --list` | List running containers. |
| `devsentry docker --top` | Rank images and named volumes by size. |
| `devsentry docker logs api` | Show the last 100 lines of container logs. |
| `devsentry docker start api` | Start a stopped container. |
| `devsentry docker stop api` | Stop a running container. |
| `devsentry docker restart api` | Restart a container. |
| `devsentry status` | Inspect CPU load, memory, disk, TCP listeners and processes. |
| `devsentry status --port 3000` | Identify the visible TCP listener on port 3000. |
| `devsentry clean` | Preview cleanup of dangling images, stopped containers, and build cache. |

Replace `api` in the container actions with an existing container name or ID.
Use `--status exited` to find stopped containers.

```bash
devsentry docker --list
devsentry docker --list --status exited
devsentry docker --top --limit 5
devsentry docker --top --all
devsentry docker --list --name api --status running
devsentry docker --top --image 'postgres:*' --volume data
```

`devsentry docker --top` is read-only. It shows up to 10 entries per category by
default. `--all` includes anonymous volumes and keeps the limit. The
`--image` and `--volume` filters apply to their respective lists.

Direct container actions run immediately with one container name or ID.
In the menu, state changes require confirmation. **Ports & processes** checks
the listener again before sending SIGTERM to the selected PID. A process
may handle or ignore this signal. Devsentry never escalates to SIGKILL.

### Interactive tools

| Screen | What it does |
| --- | --- |
| Home | Samples CPU, memory, disk and Docker every three seconds. |
| Docker overview | Shows container counts and storage used by images, volumes and build cache. |
| Containers | Shows CPU and memory, actions and live logs. Scroll up to pause following and press End to resume. The screen retains 500 lines. |
| Storage usage | Lists images and volumes by size. Select unused items to review removal. |
| Clean resources | Lists stopped containers, dangling images and build cache. |
| Smart clean | Suggests older resources and detached volumes for review. |
| Compose projects | Groups deployed services by Compose project. Start, stop or restart the listed containers after review. Restart also starts stopped services. One-off jobs are excluded from group actions. |
| Ports & processes | Refreshes TCP listeners every two seconds. Select a listener to review SIGTERM. |
| Memory by process | Ranks processes by resident memory every three seconds. |
| System status | Shows CPU, load averages, memory, disk and process counts. |
| Check for updates | Queries the public GitHub Releases API on demand. It never installs an update. |

### Review and remove resources

Run `devsentry --color` and open **Storage usage**, **Clean resources** or
**Smart clean**. Storage usage includes anonymous volumes. Clean resources
and the direct `clean` command leave all volumes intact.

1. Press **/**, type a search and press **Enter** to finish filtering.
   **Esc** clears the filter. **g** toggles grouping by Compose project
   where project labels are available.
2. Press **Space** to mark individual resources. The footer shows the selected
   count and estimated total. Multiple tags of one image count its size once.
   Shared layers and other references can reduce the space actually freed.
3. Press **Enter** to review all marked items, including any hidden by a filter.
   With nothing marked, Enter reviews just the current row. **r** reloads
   the list and clears marks.
4. Check the names and confirm. Every prompt defaults to Cancel. A failure
   stops the batch. Previous removals cannot be rolled back.

Green rows belong to running containers. Gray rows are protected by other
containers. Yellow rows are candidates. Docker references are checked again
before removal. Removing a tag can leave the image on disk.

**Volume deletion permanently erases data.** Back up important volumes first.
Storage usage and Smart clean require separate confirmation for each volume,
including when several items are selected. No removal begins until all
volume confirmations are complete.

### Smart clean

This screen starts with an empty selection. It suggests containers stopped
or never started for over 30 days, old build cache, unreferenced images and
detached volumes. **Detached volumes can be of any age.** Compose project
labels and age in days help identify old resources.

Docker does not provide a complete last-use history for images. Devsentry
uses the later of image creation and last tag time, excludes images younger
than 30 days, skips current container references and checks available
container events from the last 30 days. Treat results as suggestions. If
event history cannot be queried, image suggestions are skipped. Buildx
cache cleanup uses `until=720h`. Review the active Docker context and builder
before confirming.

### Cleanup

Run `devsentry clean` to preview the default cleanup. Combine `--images`,
`--containers` and `--cache` to narrow the scope. For example, preview
dangling images and build cache only.

```bash
devsentry clean --images --cache
```

**The next command deletes eligible resources immediately without prompting.**
Run it only after reviewing the preview and checking the active Docker context.

```bash
devsentry clean --images --cache --apply
```

`--apply` requires an explicit scope. Use `--all` on its own as the scope
for a broader cleanup. This example **only previews** containers and images
older than seven days, excluding resources labeled `keep=true`.

```bash
devsentry clean --all --older-than 168h --exclude-label keep=true
```

With `--all`, Docker prunes eligible stopped containers first, then unused
images (including tagged ones) and build cache. Images still referenced by
any remaining container are preserved. Volumes are never included.

Age filters use creation time for containers and images. Label exclusions
skip build cache, which cannot honor them. Explicit `--cache` together with
`--exclude-label` fails before cleanup. A filtered cache estimate may be unknown.
Previews are estimates. Docker evaluates filters again at execution time.
After pruning, the CLI shows Docker's reported totals by resource type.
Individual removals do not report a reclaimed byte count.

### Terminal output

Use `--json` with Docker overview, list, top, cleanup and status commands.
`--quiet` suppresses successful human-readable output.

Colors follow the terminal palette. Set `NO_COLOR=1` to disable them or run
`devsentry --color` to override that setting. JSON always stays plain.
The dashboard samples CPU usage with `top` and falls back to the one-minute
load average. Disk usage includes shared APFS space.

Automation users can rely on versioned JSON envelopes, stable exit codes, and
`--quiet`. See [CLI compatibility](CLI_COMPATIBILITY.md) and
[v1 migration notes](MIGRATING_TO_V1.md).

## Release artifacts

v1.1.0 publishes macOS `amd64` and `arm64` archives with SHA-256 checksums.
Linux and Windows are not supported by this release.
