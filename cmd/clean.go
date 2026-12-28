package cmd

import (
	"fmt"
	"strings"
	"time"

	"devsentry/internal/clean"
	sizeutil "devsentry/internal/size"

	"github.com/spf13/cobra"
)

var cleanApply bool
var cleanTimeout time.Duration
var cleanImages bool
var cleanContainers bool
var cleanCache bool
var cleanAll bool
var cleanJSON bool
var cleanOlderThan time.Duration
var cleanExcludeLabels []string

type cleanOutput struct {
	Mode      string     `json:"mode"`
	Plan      clean.Plan `json:"plan"`
	Applied   bool       `json:"applied"`
	Reclaimed []string   `json:"reclaimed,omitempty"`
}

var cleanCmd = &cobra.Command{
	Use:   "clean",
	Short: "Clean up Docker resources",
	Args:  func(cmd *cobra.Command, args []string) error { return usageArgs("clean", args) },
	RunE:  runCleanCmd,
}

func runCleanCmd(cmd *cobra.Command, args []string) error {
	if err := validateCleanFlags(cleanApply, cleanAll, cleanImages, cleanContainers, cleanCache); err != nil {
		return err
	}

	hasScope := cleanImages || cleanContainers || cleanCache
	selectAll := cleanAll || !hasScope
	opts := clean.Options{
		Timeout:       cleanTimeout,
		Images:        selectAll || cleanImages,
		Containers:    selectAll || cleanContainers,
		BuildCache:    selectAll || cleanCache,
		All:           cleanAll,
		ExcludeLabels: cleanExcludeLabels,
	}
	if cmd.Flags().Changed("exclude-label") && len(cleanExcludeLabels) == 0 {
		return usageError("clean: --exclude-label requires a key")
	}
	if len(cleanExcludeLabels) > 0 {
		if cleanCache {
			return usageError("clean: build cache cannot be filtered by label")
		}
		opts.BuildCache = false
		for _, label := range cleanExcludeLabels {
			key, _, _ := strings.Cut(label, "=")
			if strings.TrimSpace(key) == "" {
				return usageError("clean: --exclude-label requires a key")
			}
		}
	}
	if cleanOlderThan < 0 {
		return usageError("clean: --older-than must not be negative")
	}
	if cleanOlderThan > 0 {
		opts.Until = time.Now().Add(-cleanOlderThan)
	}
	plan, err := clean.BuildPlan(cmd.Context(), opts)
	if err != nil {
		return err
	}

	out := cmd.OutOrStdout()
	mode := "DRY-RUN"
	if cleanApply {
		mode = "APPLY"
	}

	if cleanJSON {
		var reclaimed []string
		if cleanApply {
			if reclaimed, err = clean.ApplyWithReport(cmd.Context(), opts); err != nil {
				return err
			}
		}
		return writeCommandJSON(out, "clean", cleanOutput{Mode: mode, Plan: plan, Applied: cleanApply, Reclaimed: reclaimed})
	}
	if quiet {
		if cleanApply {
			return clean.Apply(cmd.Context(), opts)
		}
		return nil
	}

	style := newOutputStyle(out)
	modeLabel := style.warning(mode)
	if cleanApply {
		modeLabel = style.error(mode)
	}
	fmt.Fprintf(out, "%s\n", style.title(fmt.Sprintf("Docker cleanup (%s)", modeLabel)))

	if selectAll && !opts.BuildCache {
		fmt.Fprintln(out, style.warning("  Build cache skipped (label exclusions)."))
	}
	if opts.Images {
		fmt.Fprintf(out, "  Dangling images:    %d (%s)\n", len(plan.DanglingImages), formatBytes(sumImageBytes(plan.DanglingImages)))
		if opts.All {
			fmt.Fprintf(out, "  Other unused images: %d (%s)\n", len(plan.UnusedImages), formatBytes(sumImageBytes(plan.UnusedImages)))
			for _, image := range plan.UnusedImages {
				fmt.Fprintf(out, "    %s  %s  %s\n", image.Name, image.ID, image.SizeLabel)
			}
		}
	}
	if opts.Containers {
		fmt.Fprintf(out, "  Stopped containers: %d (%s)\n", len(plan.StoppedContainers), formatBytes(sumContainerBytes(plan.StoppedContainers)))
	}
	if opts.BuildCache {
		if plan.BuildCache.Available {
			suffix := ""
			if plan.BuildCache.Approx {
				suffix = " estimated"
			}
			fmt.Fprintf(out, "  Build cache:        %s%s\n", plan.BuildCache.SizeLabel, suffix)
		} else {
			fmt.Fprintln(out, "  Build cache:        unknown")
		}
	}
	fmt.Fprintln(out)
	if len(plan.Filters) > 0 {
		fmt.Fprintf(out, "Filters: %s\n\n", strings.Join(plan.Filters, " "))
	}

	if plan.EstimateApprox && plan.EstimatedBytes == 0 {
		fmt.Fprintln(out, "Estimated reclaim: unknown")
	} else {
		prefix := ""
		if plan.EstimateApprox {
			prefix = "~"
		}
		reclaim := fmt.Sprintf("%s%s", prefix, formatBytes(plan.EstimatedBytes))
		fmt.Fprintf(out, "Estimated reclaim: %s\n", style.success(reclaim))
	}

	if !cleanApply {
		fmt.Fprintln(out, style.warning("Dry-run only. Nothing was removed."))
		fmt.Fprintf(out, "Apply with: devsentry clean %s --apply\n", cleanCommandArgs())
		return nil
	}

	reclaimed, err := clean.ApplyWithReport(cmd.Context(), opts)
	for _, value := range reclaimed {
		fmt.Fprintln(out, "Reclaimed by Docker ·", value)
	}
	if err != nil {
		return err
	}

	fmt.Fprintln(out, style.success("Cleanup completed."))
	return nil
}

func init() {
	cleanCmd.Flags().BoolVar(&cleanApply, "apply", false, "Execute the cleanup commands")
	cleanCmd.Flags().BoolVar(&cleanImages, "images", false, "Clean dangling images")
	cleanCmd.Flags().BoolVar(&cleanContainers, "containers", false, "Clean stopped containers")
	cleanCmd.Flags().BoolVar(&cleanCache, "cache", false, "Clean the Docker build cache")
	cleanCmd.Flags().BoolVar(&cleanAll, "all", false, "Also clean all images unused after stopped containers are removed")
	cleanCmd.Flags().BoolVar(&cleanJSON, "json", false, "Output JSON")
	cleanCmd.Flags().DurationVar(&cleanTimeout, "timeout", 60*time.Second, "Timeout for Docker commands")
	cleanCmd.Flags().DurationVar(&cleanOlderThan, "older-than", 0, "Only clean resources older than this duration")
	cleanCmd.Flags().StringSliceVar(&cleanExcludeLabels, "exclude-label", nil, "Exclude resources with a Docker label")
}

func validateCleanFlags(apply, all, images, containers, cache bool) error {
	hasIndividualScope := images || containers || cache
	if all && hasIndividualScope {
		return usageError("clean: --all cannot be combined with --images, --containers, or --cache")
	}
	if apply && !all && !hasIndividualScope {
		return usageError("clean: --apply requires --images, --containers, --cache, or --all")
	}
	return nil
}

func cleanScopeArgs(all, images, containers, cache bool) string {
	if all {
		return "--all"
	}

	args := make([]string, 0, 3)
	if images {
		args = append(args, "--images")
	}
	if containers {
		args = append(args, "--containers")
	}
	if cache {
		args = append(args, "--cache")
	}
	if len(args) == 0 {
		args = append(args, "--images", "--containers", "--cache")
	}
	return strings.Join(args, " ")
}

func cleanCommandArgs() string {
	args := cleanScopeArgs(cleanAll, cleanImages, cleanContainers, cleanCache)
	if len(cleanExcludeLabels) > 0 && !cleanAll && !cleanImages && !cleanContainers {
		args = "--images --containers"
	}
	if cleanOlderThan > 0 {
		args += " --older-than " + cleanOlderThan.String()
	}
	for _, label := range cleanExcludeLabels {
		args += " --exclude-label '" + strings.ReplaceAll(label, "'", `'\''`) + "'"
	}
	return args
}

func sumImageBytes(items []clean.ImageItem) uint64 {
	var total uint64
	for _, item := range items {
		total += item.SizeBytes
	}
	return total
}

func sumContainerBytes(items []clean.ContainerItem) uint64 {
	var total uint64
	for _, item := range items {
		total += item.SizeBytes
	}
	return total
}

func formatBytes(bytes uint64) string {
	return sizeutil.Format(bytes)
}
