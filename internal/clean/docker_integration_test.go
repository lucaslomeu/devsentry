package clean

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"devsentry/internal/docker"
)

// Opt in only. All mutations are restricted to resources created in this test.
func TestDockerIsolatedRemoval(t *testing.T) {
	if os.Getenv("DEVSENTRY_INTEGRATION") != "1" {
		t.Skip("requires a local Docker daemon and alpine:3.22")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	run := func(args ...string) string {
		t.Helper()
		out, err := docker.Run(ctx, 30*time.Second, args...)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(out)
	}
	project := fmt.Sprintf("devsentrycheck%d", time.Now().UnixNano())
	volume := run("volume", "create", "--label", docker.ProjectLabel+"="+project)
	defer func() { docker.Run(context.Background(), 0, "volume", "rm", volume) }()
	id := run("create", "--network", "none", "--label", docker.ProjectLabel+"="+project, "--label", "com.docker.compose.service=example", "--volume", volume+":/scratch", "alpine:3.22", "sh", "-c", "echo ready; trap 'exit 0' TERM; while :; do sleep 1; done")
	if !fullID.MatchString(id) {
		t.Fatal("unexpected container ID")
	}
	defer func() { docker.Run(context.Background(), 0, "rm", "-f", id) }()
	items, err := docker.Workloads(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ids := docker.ProjectTargets(items, project, "start")
	if len(ids) != 1 || ids[0] != id {
		t.Fatal("wrong project membership")
	}
	for _, action := range []string{"start", "restart", "stop"} {
		if _, err = docker.RunProject(ctx, project, action, ids); err != nil {
			t.Fatal(err)
		}
		if action == "start" {
			if _, err = docker.Stats(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
	var logs []string
	if err := docker.FollowLogs(ctx, id, func(s string) { logs = append(logs, s) }); err != nil || !strings.Contains(strings.Join(logs, " "), "ready") {
		t.Fatalf("log stream: %v", err)
	}
	inv, err := docker.Storage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var selected docker.TopItem
	for _, v := range inv.Volumes {
		if v.Name == volume {
			selected = v
		}
	}
	if selected.Name != volume || len(selected.Users) != 1 || selected.Project != project {
		t.Fatalf("volume mapping failed: %v", selected)
	}
	if _, err := ReviewStorage(ctx, "volume", selected); err == nil {
		t.Fatal("stopped container did not protect volume")
	}
	if _, err := Remove(ctx, Target{Kind: "container", ID: id}); err != nil {
		t.Fatal(err)
	}
	target, err := ReviewStorage(ctx, "volume", selected)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := target.Remove(ctx); err != nil {
		t.Fatal(err)
	}

	// Import an empty fixture instead of retagging any existing image.
	var data bytes.Buffer
	w := tar.NewWriter(&data)
	if err := w.WriteHeader(&tar.Header{Name: project, Mode: 0600}); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	tag := project + ":test"
	cmd := exec.CommandContext(ctx, "docker", "import", "-", tag)
	cmd.Stdin = &data
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	imageID := strings.TrimSpace(string(out))
	defer func() { docker.Run(context.Background(), 0, "image", "rm", "--no-prune", tag) }()
	target, err = ReviewStorage(ctx, "image", docker.TopItem{ImageID: imageID, Name: tag})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := target.Remove(ctx); err != nil {
		t.Fatal(err)
	}
	if run("image", "ls", "-q", tag) != "" {
		t.Fatal("test image still present")
	}
}
