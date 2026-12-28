package clean

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"devsentry/internal/docker"
)

const SmartAge = 30 * 24 * time.Hour

// Docker has no reliable image last-use timestamp. Exclude recent tags,
// every current reference, and images referenced by recent container events.
func RecentImages(ctx context.Context, now time.Time) (map[string]bool, error) {
	out, err := docker.Run(ctx, 0, "events", "--since", now.Add(-SmartAge).Format(time.RFC3339), "--until", now.Format(time.RFC3339), "--filter", "type=container", "--format", `{{json .Actor.Attributes}}`)
	if err != nil {
		return nil, err
	}
	used := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		if line == "" {
			continue
		}
		var attrs map[string]string
		if err := json.Unmarshal([]byte(line), &attrs); err != nil {
			return nil, err
		}
		if ref := attrs["image"]; ref != "" {
			used[ref] = true
		}
	}
	return used, nil
}

func OldCache(ctx context.Context) (uint64, bool, error) {
	out, err := docker.Run(ctx, 0, "buildx", "du", "--filter", "until=720h", "--format", "{{json .}}")
	if err != nil {
		return 0, false, err
	}
	var total uint64
	found := false
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var row struct {
			Reclaimable           bool
			Size                  uint64
			LastUsedAt, CreatedAt time.Time
		}
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			return 0, false, err
		}
		last := row.LastUsedAt
		if last.IsZero() {
			last = row.CreatedAt
		}
		if row.Reclaimable && !last.IsZero() && time.Since(last) > SmartAge {
			found = true
			total += row.Size
		}
	}
	return total, found, nil
}

func RemoveOldCache(ctx context.Context) (string, error) {
	out, err := docker.Run(ctx, defaultCleanTimeout, "buildx", "prune", "--filter", "until=720h", "--force")
	if err != nil {
		return "", err
	}
	total, _ := parseReclaimedSpace(out)
	if total == "" {
		total = "unknown"
	}
	return "Old build cache · reclaimed " + total, nil
}

func RemoveInactive(ctx context.Context, item docker.TopItem) (string, error) {
	current, err := docker.Workloads(ctx)
	if err != nil {
		return "", err
	}
	for _, c := range current {
		if c.ID == item.ContainerID && c.Name == item.Name && !c.InactiveSince.IsZero() && c.InactiveSince.Equal(item.Since) && time.Since(c.InactiveSince) > SmartAge {
			return Remove(ctx, Target{Kind: "container", ID: c.ID})
		}
	}
	return "", fmt.Errorf("container changed or is no longer inactive")
}
