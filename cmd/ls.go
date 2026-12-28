package cmd

import (
	"fmt"
	"strings"

	"devsentry/internal/docker"

	"github.com/spf13/cobra"
)

var dockerLsCmd = &cobra.Command{
	Use:   "ls",
	Short: "List running Docker containers",
	Args:  func(cmd *cobra.Command, args []string) error { return usageArgs("docker ls", args) },
	RunE:  runDockerLs,
}

var lsAliasCmd = &cobra.Command{
	Use:    "ls",
	Short:  "List running Docker containers",
	Hidden: true,
	Args:   func(cmd *cobra.Command, args []string) error { return usageArgs("ls", args) },
	RunE:   runDockerLs,
}

var dockerLsJSON bool

func runDockerLs(cmd *cobra.Command, args []string) error {
	containers, err := docker.ListRunningContainersWithFilters(cmd.Context(), docker.ContainerFilters{
		Names:    dockerFilterNames,
		Images:   dockerFilterImages,
		Statuses: dockerFilterStatuses,
	})
	if err != nil {
		return err
	}

	out := cmd.OutOrStdout()
	if dockerLsJSON {
		return writeCommandJSON(out, "docker.list", containers)
	}
	if quiet {
		return nil
	}

	style := newOutputStyle(out)
	// Pad plain cells before applying ANSI so all four columns stay aligned.
	name, image, state := len("NAME"), len("IMAGE"), len("STATUS")
	for _, c := range containers {
		name = max(name, len(c.Name))
		image = max(image, len(c.Image))
		state = max(state, len(c.Status))
	}
	format := "%-*s  %-*s  %s  %s"
	pad := func(value string) string { return value + strings.Repeat(" ", state-len(value)) }
	fmt.Fprintln(out, style.header(fmt.Sprintf(format, name, "NAME", image, "IMAGE", pad("STATUS"), "PORTS")))
	for _, c := range containers {
		ports := c.Ports
		if ports == "" {
			ports = style.muted("-")
		}
		fmt.Fprintf(out, format+"\n", name, c.Name, image, c.Image, style.state(pad(c.Status)), ports)
	}
	return nil
}

func init() {
	dockerLsCmd.Flags().BoolVar(&dockerLsJSON, "json", false, "Output JSON")
	lsAliasCmd.Flags().BoolVar(&dockerLsJSON, "json", false, "Output JSON")
	for _, command := range []*cobra.Command{dockerLsCmd, lsAliasCmd} {
		command.Flags().StringSliceVar(&dockerFilterNames, "name", nil, "Filter containers by name")
		command.Flags().StringSliceVar(&dockerFilterImages, "image", nil, "Filter containers by image")
		command.Flags().StringSliceVar(&dockerFilterStatuses, "status", nil, "Filter containers by status")
	}
}
