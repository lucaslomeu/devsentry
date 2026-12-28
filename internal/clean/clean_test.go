package clean

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const fakeDockerScript = `#!/bin/sh
printf '%s\n' "$*" >> "$FAKE_DOCKER_LOG"
if [ "$1" = "image" ] && [ "$2" = "ls" ]; then
  printf '%s\n' '{"ID":"sha256:abc123","Size":"10MB"}'
fi
exit 0
`

func setupFakeDocker(t *testing.T) string {
	t.Helper()
	return setupFakeDockerScript(t, fakeDockerScript)
}

func setupFakeDockerScript(t *testing.T, script string) string {
	t.Helper()

	dir := t.TempDir()
	dockerPath := filepath.Join(dir, "docker")
	if err := os.WriteFile(dockerPath, []byte(script), 0o755); err != nil {
		t.Fatalf("failed to write fake docker: %v", err)
	}

	logPath := filepath.Join(dir, "commands.log")
	t.Setenv("PATH", dir)
	t.Setenv("FAKE_DOCKER_LOG", logPath)
	return logPath
}

func TestAllModeIncludesImagesUsedOnlyByStoppedContainers(t *testing.T) {
	const script = `#!/bin/sh
printf '%s\n' "$*" >> "$FAKE_DOCKER_LOG"
if [ "$1 $2" = "image ls" ]; then
  printf '%s\n' '{"ID":"sha256:aaa","Repository":"kibana","Tag":"7.12.0","Size":"1GB"}'
  printf '%s\n' '{"ID":"sha256:bbb","Repository":"postgres","Tag":"16","Size":"300MB"}'
  printf '%s\n' '{"ID":"sha256:ccc","Repository":"node","Tag":"22-alpine","Size":"100MB"}'
  printf '%s\n' '{"ID":"sha256:ddd","Repository":"<none>","Tag":"<none>","Size":"50MB"}'
elif [ "$1 $2" = "ps -q" ]; then
  printf '%s\n' 'running-container'
elif [ "$1 $2" = "container inspect" ]; then
  printf '%s\n' 'sha256:aaa'
fi
exit 0
`
	setupFakeDockerScript(t, script)

	dangling, unused, total, err := listImageCleanupCandidates(context.Background(), 0, true, true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(dangling) != 1 || dangling[0].ID != "ddd" {
		t.Fatalf("unexpected dangling images: %#v", dangling)
	}
	if len(unused) != 2 || unused[0].Name != "postgres:16" || unused[1].Name != "node:22-alpine" {
		t.Fatalf("unexpected unused images: %#v", unused)
	}
	expected := uint64(450 * 1024 * 1024)
	if total != expected {
		t.Fatalf("unexpected total: got %d, want %d", total, expected)
	}
}

func TestParseContainerSize(t *testing.T) {
	bytes, label, err := parseContainerSize("12.3MB (virtual 50.2MB)")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	expected := uint64(123 * 1024 * 1024 / 10)
	if bytes != expected {
		t.Fatalf("unexpected bytes: %d", bytes)
	}
	if label != "12.3MB" {
		t.Fatalf("unexpected label: %q", label)
	}
}

func TestParseContainerSizeEmpty(t *testing.T) {
	bytes, label, err := parseContainerSize("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if bytes != 0 || label != "0B" {
		t.Fatalf("unexpected result: %d %s", bytes, label)
	}
}

func TestParseReclaimedSpace(t *testing.T) {
	label, bytes := parseReclaimedSpace("Total reclaimed space: 2.1GB\n")
	if label != "2.1GB" {
		t.Fatalf("unexpected label: %q", label)
	}

	expected := uint64(21 * 1024 * 1024 * 1024 / 10)
	if bytes != expected {
		t.Fatalf("unexpected bytes: %d", bytes)
	}
}

func TestParseSizeToBytesInvalid(t *testing.T) {
	_, err := parseSizeToBytes("GB")
	if err == nil {
		t.Fatal("expected error")
	}
	expected := "invalid size: \"GB\""
	if err.Error() != expected {
		t.Fatalf("unexpected error: %q", err.Error())
	}
}

func TestBuildPlanOnlyCollectsSelectedScope(t *testing.T) {
	logPath := setupFakeDocker(t)

	plan, err := BuildPlan(context.Background(), Options{Images: true})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(plan.DanglingImages) != 1 {
		t.Fatalf("unexpected images: %#v", plan.DanglingImages)
	}
	if len(plan.StoppedContainers) != 0 || plan.BuildCache.Available {
		t.Fatalf("unselected scopes should be empty: %#v", plan)
	}

	commands := readFakeDockerLog(t, logPath)
	if len(commands) != 2 || !strings.HasPrefix(commands[0], "image ls ") || commands[1] != "ps -a -q" {
		t.Fatalf("unexpected commands: %#v", commands)
	}
}

func TestApplyExecutesOnlySelectedScopes(t *testing.T) {
	tests := []struct {
		name     string
		opts     Options
		expected []string
	}{
		{
			name:     "images only",
			opts:     Options{Images: true},
			expected: []string{"image prune -f"},
		},
		{
			name:     "containers and cache",
			opts:     Options{Containers: true, BuildCache: true},
			expected: []string{"container prune -f", "builder prune -f"},
		},
		{
			name:     "default remains all scopes",
			opts:     Options{},
			expected: []string{"container prune -f", "image prune -f", "builder prune -f"},
		},
		{
			name:     "all removes unused images after containers",
			opts:     Options{All: true},
			expected: []string{"container prune -f", "image prune -a -f", "builder prune -f"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logPath := setupFakeDocker(t)

			if err := Apply(context.Background(), tt.opts); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			commands := readFakeDockerLog(t, logPath)
			if strings.Join(commands, "\n") != strings.Join(tt.expected, "\n") {
				t.Fatalf("unexpected commands: %#v", commands)
			}
		})
	}
}

func TestCleanupFilterArgsAreStable(t *testing.T) {
	until := time.Date(2026, 10, 15, 12, 30, 0, 0, time.FixedZone("UTC-3", -3*60*60))
	got := cleanupFilterArgs(Options{
		Until:         until,
		ExcludeLabels: []string{"keep=true", "team=platform"},
	})
	want := []string{
		"--filter", "until=2026-10-15T15:30:00Z",
		"--filter", "label!=keep=true",
		"--filter", "label!=team=platform",
	}
	if !strings.EqualFold(strings.Join(got, "\x00"), strings.Join(want, "\x00")) {
		t.Fatalf("unexpected cleanup filters: %#v", got)
	}
}

func readFakeDockerLog(t *testing.T, path string) []string {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to read fake docker log: %v", err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

func TestFilteredPlanInspectsAgeAndLabelsWithoutPruning(t *testing.T) {
	log := setupFakeDockerScript(t, `#!/bin/sh
printf '%s\n' "$*" >> "$FAKE_DOCKER_LOG"
case "$1 $2" in
  "ps -a")
    case "$3" in
      -q) printf 'old\nkeep\nnew\n' ;;
      *) printf '%s\n' '{"ID":"old","Size":"1MB"}' '{"ID":"keep","Size":"2MB"}' '{"ID":"new","Size":"3MB"}' ;;
    esac ;;
  "container inspect")
    case "$4" in
      '{{.Image}}') echo sha256:protected ;;
      *) printf '%s\n' '{"id":"old","created":"2025-01-01T00:00:00Z"}' '{"id":"keep","created":"2025-01-01T00:00:00Z","labels":{"keep":"true"}}' '{"id":"new","created":"2026-01-02T00:00:00Z"}' ;;
    esac ;;
  "image ls") echo '{"ID":"sha256:protected","Size":"30MB"}' ;;
  "image inspect") echo '{"id":"sha256:protected","created":"2025-01-01T00:00:00Z"}' ;;
esac
`)
	opts := Options{All: true, Until: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), ExcludeLabels: []string{"keep=true"}}
	p, err := BuildPlan(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.DanglingImages) != 0 || len(p.StoppedContainers) != 1 || p.StoppedContainers[0].ID != "old" || p.EstimatedBytes != 1024*1024 {
		t.Fatalf("plan: %+v", p)
	}
	calls := strings.Join(readFakeDockerLog(t, log), "\n")
	for _, forbidden := range []string{"prune", "until=", "label!=", "system df"} {
		if strings.Contains(calls, forbidden) {
			t.Fatalf("unexpected %s in %s", forbidden, calls)
		}
	}
	if !strings.Contains(calls, "{{.Image}} keep new") {
		t.Fatal(calls)
	}
	if err := Apply(t.Context(), opts); err != nil {
		t.Fatal(err)
	}
	calls = strings.Join(readFakeDockerLog(t, log), "\n")
	if strings.Contains(calls, "builder prune") || strings.Count(calls, "--filter until=2026-01-01T00:00:00Z --filter label!=keep=true") != 2 {
		t.Fatal(calls)
	}
}

func TestRemoveRechecksExactSelection(t *testing.T) {
	id := strings.Repeat("a", 64)
	t.Setenv("SELECTED_ID", id)
	log := setupFakeDockerScript(t, `#!/bin/sh
printf '%s\n' "$*" >> "$FAKE_DOCKER_LOG"
if [ "$1" = "ps" ]; then printf '{"ID":"%s","Names":"one","Size":"0B"}\n' "$SELECTED_ID"; fi
`)
	for _, other := range []string{"", id[:12], strings.Repeat("b", 64)} {
		if _, err := Remove(t.Context(), Target{Kind: "container", ID: other}); err == nil {
			t.Fatal("accepted stale or partial ID")
		}
	}
	if _, err := Remove(t.Context(), Target{Kind: "container", ID: id}); err != nil {
		t.Fatal(err)
	}
	calls := strings.Join(readFakeDockerLog(t, log), "\n")
	if strings.Count(calls, " rm ") != 1 || strings.Contains(calls, "prune") || !strings.HasSuffix(calls, "container rm "+id) {
		t.Fatal(calls)
	}
}

func TestApplyReport(t *testing.T) {
	setupFakeDockerScript(t, `#!/bin/sh
case "$1" in
  container) echo "Total reclaimed space: 13.5MB" ;;
  builder) printf 'Total:\t1.2GB\n' ;;
esac
`)
	got, err := ApplyWithReport(t.Context(), Options{})
	if err != nil || strings.Join(got, ",") != "container: 13.5MB,image: unknown,builder: 1.2GB" {
		t.Fatalf("%v %v", got, err)
	}
}
