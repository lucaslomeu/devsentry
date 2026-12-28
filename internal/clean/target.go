package clean

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"devsentry/internal/clierr"
	"devsentry/internal/docker"
)

type Target struct {
	Kind string
	ID   string
}

var fullID = regexp.MustCompile(`^[a-f0-9]{64}$`)

// Remove only the confirmed ID. Never force removal or prune siblings.
func Remove(ctx context.Context, target Target) (string, error) {
	if target.Kind == "cache" && target.ID == "" {
		report, err := ApplyWithReport(ctx, Options{BuildCache: true})
		return "Reclaimed by Docker · " + strings.Join(report, ", "), err
	}
	if !fullID.MatchString(target.ID) || (target.Kind != "container" && target.Kind != "image") {
		return "", fmt.Errorf("clean: invalid selection")
	}
	plan, err := BuildPlan(ctx, Options{Images: target.Kind == "image", Containers: target.Kind == "container"})
	if err != nil {
		return "", err
	}
	eligible := false
	for _, c := range plan.StoppedContainers {
		if c.FullID == target.ID {
			eligible = true
		}
	}
	for _, img := range plan.DanglingImages {
		if img.FullID == target.ID {
			eligible = true
		}
	}
	if !eligible {
		return "", fmt.Errorf("clean: resource changed or is in use, refresh before retrying")
	}
	args := []string{target.Kind, "rm"}
	if target.Kind == "image" {
		args = append(args, "--no-prune")
	}
	_, err = docker.Run(ctx, defaultCleanTimeout, append(args, target.ID)...)
	if err != nil {
		return "", clierr.Wrap(clierr.ErrMutation, err)
	}
	return fmt.Sprintf("Removed %s %s · Docker did not report reclaimed bytes", target.Kind, shortenID(target.ID)), nil
}
