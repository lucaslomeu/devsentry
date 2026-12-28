package docker

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"devsentry/internal/clierr"
)

var containerRef = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

func ContainerAction(ctx context.Context, action, ref string) (string, error) {
	if !containerRef.MatchString(ref) {
		return "", clierr.Wrap(clierr.ErrUsage, fmt.Errorf("docker: invalid container name or ID"))
	}
	switch action {
	case "logs":
		return Run(ctx, DefaultTimeout, "logs", "--tail", "100", ref)
	case "start", "stop", "restart":
		out, err := Run(ctx, 30*time.Second, action, ref)
		return out, clierr.Wrap(clierr.ErrMutation, err)
	default:
		return "", clierr.Wrap(clierr.ErrUsage, fmt.Errorf("docker: invalid action %q", action))
	}
}
