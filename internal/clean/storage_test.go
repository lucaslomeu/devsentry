package clean

import (
	"strings"
	"testing"

	"devsentry/internal/docker"
)

const storageDocker = `#!/bin/sh
printf '%s\n' "$*" >> "$FAKE_DOCKER_LOG"
case "$1 $2" in
 "ps -a") echo "$CONTAINERS";;
 "image inspect") printf '{"id":"%s","tags":["%s"]}\n' "$ID" "$TAG";;
 "volume inspect") printf '{"name":"data","driver":"local","created":"%s"}\n' "$CREATED";;
 "image rm") echo "Untagged: $4";;
 "volume rm") echo "$3";;
 *) exit 1;;
esac
`

func TestStorageRemoval(t *testing.T) {
	id := "sha256:" + strings.Repeat("a", 64)
	for _, tc := range []struct {
		kind           string
		item           docker.TopItem
		filter, remove string
	}{
		{"image", docker.TopItem{ImageID: id, Name: "registry:5000/api:v1"}, "ancestor=" + id, "image rm --no-prune registry:5000/api:v1"},
		{"volume", docker.TopItem{Name: "data"}, "volume=data", "volume rm data"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			log := setupFakeDockerScript(t, storageDocker)
			t.Setenv("ID", id)
			t.Setenv("TAG", tc.item.Name)
			t.Setenv("CREATED", "2026-12-01")
			t.Setenv("CONTAINERS", "stopped-db")
			if _, err := ReviewStorage(t.Context(), tc.kind, tc.item); err == nil || !strings.Contains(err.Error(), "stopped-db") {
				t.Fatalf("in use: %v", err)
			}
			t.Setenv("CONTAINERS", "")
			target, err := ReviewStorage(t.Context(), tc.kind, tc.item)
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("CONTAINERS", "new-user")
			if _, err = target.Remove(t.Context()); err == nil {
				t.Fatal("did not recheck references")
			}
			t.Setenv("CONTAINERS", "")
			t.Setenv("TAG", "other:latest")
			t.Setenv("CREATED", "2026-12-02")
			if _, err = target.Remove(t.Context()); err == nil {
				t.Fatal("accepted changed resource")
			}
			t.Setenv("TAG", tc.item.Name)
			t.Setenv("CREATED", "2026-12-01")
			if _, err = target.Remove(t.Context()); err != nil {
				t.Fatal(err)
			}
			calls := strings.Join(readFakeDockerLog(t, log), "\n")
			if !strings.Contains(calls, "ps -a --filter "+tc.filter+" ") || strings.Count(calls, " rm ") != 1 || !strings.HasSuffix(calls, tc.remove) || strings.Contains(calls, "prune -f") {
				t.Fatal(calls)
			}
		})
	}
}
