package docker

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"time"

	"devsentry/internal/clierr"
)

type Usage struct{ CPUPerc, MemUsage, Name string }

func Stats(ctx context.Context) (map[string]Usage, error) {
	out, err := Run(ctx, 8*time.Second, "stats", "--no-stream", "--format", "{{json .}}")
	if err != nil {
		return nil, err
	}
	stats := map[string]Usage{}
	for _, line := range strings.Split(out, "\n") {
		if line == "" {
			continue
		}
		var row Usage
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			return nil, err
		}
		row.MemUsage, _, _ = strings.Cut(row.MemUsage, " / ")
		stats[row.Name] = row
	}
	return stats, nil
}

func FollowLogs(ctx context.Context, id string, send func(string)) error {
	if !containerRef.MatchString(id) {
		return fmt.Errorf("invalid container ID")
	}
	cmd := exec.CommandContext(ctx, "docker", "logs", "--tail", "100", "--follow", id)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return err
	}
	scan := bufio.NewScanner(stdout)
	scan.Buffer(make([]byte, 4096), 1024*1024)
	for scan.Scan() {
		send(scan.Text())
	}
	if err := scan.Err(); err != nil {
		stdout.Close()
		cmd.Wait()
		return err
	}
	return cmd.Wait()
}

func ProjectTargets(items []Workload, project, action string) []string {
	var ids []string
	for _, w := range items {
		if project == "" || w.Project != project || w.Service == "" || w.OneOff {
			continue
		}
		switch action {
		case "start":
			if w.State != "created" && w.State != "exited" {
				continue
			}
		case "stop":
			if w.State != "running" {
				continue
			}
		case "restart":
			if w.State != "running" && w.State != "exited" && w.State != "created" {
				continue
			}
		default:
			continue
		}
		ids = append(ids, w.ID)
	}
	slices.Sort(ids)
	return ids
}

// Apply only to the confirmed set of deployed service containers. One-off
// compose run jobs and services added after the preview are never started.
func RunProject(ctx context.Context, project, action string, expected []string) (string, error) {
	items, err := Workloads(ctx)
	if err != nil {
		return "", err
	}
	ids := ProjectTargets(items, project, action)
	if len(ids) == 0 || !slices.Equal(ids, expected) {
		return "", fmt.Errorf("project changed, refresh before retrying")
	}
	for _, id := range ids {
		if !containerRef.MatchString(id) {
			return "", fmt.Errorf("invalid project member")
		}
	}
	out, err := Run(ctx, 2*time.Minute, append([]string{action}, ids...)...)
	return out, clierr.Wrap(clierr.ErrMutation, err)
}
