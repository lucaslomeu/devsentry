package cmd

import (
	"fmt"

	"devsentry/internal/docker"

	"github.com/spf13/cobra"
)

func init() {
	for action, description := range map[string]string{
		"start":   "Start a container",
		"stop":    "Stop a container",
		"restart": "Restart a container",
		"logs":    "Show the last 100 log lines",
	} {
		dockerCmd.AddCommand(&cobra.Command{
			Use: action + " CONTAINER", Short: description,
			Args: func(cmd *cobra.Command, args []string) error {
				if len(args) != 1 {
					return usageError("docker %s: expected one container name or ID", action)
				}
				return nil
			},
			RunE: func(cmd *cobra.Command, args []string) error {
				out, err := docker.ContainerAction(cmd.Context(), action, args[0])
				if err != nil || quiet {
					return err
				}
				_, err = fmt.Fprint(cmd.OutOrStdout(), out)
				return err
			},
		})
	}
}
