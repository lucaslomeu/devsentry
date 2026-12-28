package clean

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"devsentry/internal/docker"
)

// List commands do not accept prune's until and negative label filters.
// Inspect creation times and labels without reading the container environment.
func eligibleIDs(ctx context.Context, kind string, ids []string, opts Options) (map[string]bool, error) {
	if len(ids) == 0 || (opts.Until.IsZero() && len(opts.ExcludeLabels) == 0) {
		return nil, nil
	}
	eligible := make(map[string]bool)
	for len(ids) > 0 {
		n := min(100, len(ids))
		args := []string{kind, "inspect", "--format", `{"id":{{json .Id}},"created":{{json .Created}},"labels":{{json (index .Config "Labels")}}}`}
		out, err := docker.Run(ctx, opts.Timeout, append(args, ids[:n]...)...)
		if err != nil {
			return nil, err
		}
		for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
			var item struct {
				ID      string
				Created time.Time
				Labels  map[string]string
			}
			if err := json.Unmarshal([]byte(line), &item); err != nil || item.ID == "" || item.Created.IsZero() {
				return nil, fmt.Errorf("clean: missing or invalid %s metadata", kind)
			}
			ok := opts.Until.IsZero() || item.Created.Before(opts.Until.Truncate(time.Second))
			for _, label := range opts.ExcludeLabels {
				key, value, exact := strings.Cut(label, "=")
				if got, exists := item.Labels[key]; exists && (!exact || got == value) {
					ok = false
				}
			}
			eligible[normalizeImageID(item.ID)] = ok
		}
		for _, id := range ids[:n] {
			if _, exists := eligible[normalizeImageID(id)]; !exists {
				return nil, fmt.Errorf("clean: missing %s metadata for %s", kind, shortenID(id))
			}
		}
		ids = ids[n:]
	}
	return eligible, nil
}
