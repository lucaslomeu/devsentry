package status

import (
	"context"
	"fmt"
	"os"
	"slices"
	"syscall"
)

// TerminateListener revalidates the exact listener after confirmation.
func TerminateListener(ctx context.Context, target PortInfo) error {
	if target.PID <= 1 || target.PID == os.Getpid() || !target.InUse {
		return fmt.Errorf("status: invalid listener")
	}
	listeners, err := Listeners(ctx)
	if err != nil {
		return err
	}
	if !slices.Contains(listeners, target) {
		return fmt.Errorf("status: listener changed, refresh before retrying")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return syscall.Kill(target.PID, syscall.SIGTERM)
}
