package clean

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"devsentry/internal/clierr"
	"devsentry/internal/docker"
	sizeutil "devsentry/internal/size"
)

const defaultCleanTimeout = 60 * time.Second

type Options struct {
	Timeout       time.Duration
	Images        bool
	Containers    bool
	BuildCache    bool
	All           bool
	Individual    bool // Each item must be removable independently.
	Until         time.Time
	ExcludeLabels []string
}

type Plan struct {
	DanglingImages    []ImageItem     `json:"dangling_images"`
	UnusedImages      []ImageItem     `json:"unused_images"`
	StoppedContainers []ContainerItem `json:"stopped_containers"`
	BuildCache        BuildCacheInfo  `json:"build_cache"`
	PlannedActions    []string        `json:"planned_actions"`
	EstimatedBytes    uint64          `json:"estimated_bytes"`
	EstimateApprox    bool            `json:"estimate_approx"`
	Filters           []string        `json:"filters"`
}

type ImageItem struct {
	FullID    string `json:"-"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	SizeBytes uint64 `json:"size_bytes"`
	SizeLabel string `json:"size"`
}

type ContainerItem struct {
	FullID    string `json:"-"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	SizeBytes uint64 `json:"size_bytes"`
	SizeLabel string `json:"size"`
}

type BuildCacheInfo struct {
	SizeBytes uint64 `json:"size_bytes"`
	SizeLabel string `json:"size"`
	Available bool   `json:"available"`
	Approx    bool   `json:"approx"`
}

type imageRow struct {
	ID         string `json:"ID"`
	Repository string `json:"Repository"`
	Tag        string `json:"Tag"`
	Size       string `json:"Size"`
}

type containerRow struct {
	ID    string `json:"ID"`
	Names string `json:"Names"`
	Size  string `json:"Size"`
}

// BuildPlan collects the items that would be cleaned and estimates reclaimable space.
func BuildPlan(ctx context.Context, opts Options) (Plan, error) {
	timeout := normalizeTimeout(opts.Timeout)
	imagesSelected, containersSelected, cacheSelected := selectedScopes(opts)

	var containers []ContainerItem
	var containersTotal uint64
	if containersSelected {
		var err error
		containers, containersTotal, err = listStoppedContainersWithFilters(ctx, timeout, opts)
		if err != nil {
			return Plan{}, err
		}
	}

	var images []ImageItem
	var unusedImages []ImageItem
	var imagesTotal uint64
	if imagesSelected {
		var err error
		images, unusedImages, imagesTotal, err = listImageCleanupCandidatesWithFilters(ctx, timeout, opts.All, containersSelected && !opts.Individual, opts, containers)
		if err != nil {
			return Plan{}, err
		}
	}

	var buildCache BuildCacheInfo
	if cacheSelected && opts.Until.IsZero() {
		var err error
		buildCache, err = getBuildCacheFromSystemDF(ctx, timeout)
		if err != nil {
			return Plan{}, err
		}
	}

	plannedActions := make([]string, 0, 3)
	if containersSelected {
		plannedActions = append(plannedActions, "docker container prune")
	}
	if imagesSelected {
		action := "docker image prune"
		if opts.All {
			action += " -a"
		}
		plannedActions = append(plannedActions, action)
	}
	if cacheSelected {
		plannedActions = append(plannedActions, "docker builder prune")
	}

	estimated := imagesTotal + containersTotal
	estimateApprox := opts.All
	if cacheSelected {
		if buildCache.Available {
			estimated += buildCache.SizeBytes
			if buildCache.Approx {
				estimateApprox = true
			}
		} else {
			estimateApprox = true
		}
	}

	return Plan{
		DanglingImages:    images,
		UnusedImages:      unusedImages,
		StoppedContainers: containers,
		BuildCache:        buildCache,
		PlannedActions:    plannedActions,
		EstimatedBytes:    estimated,
		EstimateApprox:    estimateApprox,
		Filters:           cleanupFilterArgs(opts),
	}, nil
}

// Apply executes the cleanup commands.
func Apply(ctx context.Context, opts Options) error {
	_, err := ApplyWithReport(ctx, opts)
	return err
}

// Keep Docker's original units and precision. A missing total is not zero.
func ApplyWithReport(ctx context.Context, opts Options) ([]string, error) {
	images, containers, cache := selectedScopes(opts)
	var totals []string
	for _, scope := range []struct {
		name     string
		selected bool
	}{{"container", containers}, {"image", images}, {"builder", cache}} {
		if !scope.selected {
			continue
		}
		args := []string{scope.name, "prune", "-f"}
		if scope.name == "image" && opts.All {
			args = []string{"image", "prune", "-a", "-f"}
		}
		out, err := docker.Run(ctx, normalizeTimeout(opts.Timeout), append(args, cleanupFilterArgs(opts)...)...)
		if err != nil {
			return totals, clierr.Wrap(clierr.ErrMutation, err)
		}
		label, _ := parseReclaimedSpace(out)
		if label == "" {
			label = "unknown"
		}
		totals = append(totals, scope.name+": "+label)
	}
	return totals, nil
}

func selectedScopes(opts Options) (images, containers, cache bool) {
	if !opts.Images && !opts.Containers && !opts.BuildCache {
		return true, true, len(opts.ExcludeLabels) == 0
	}
	return opts.Images, opts.Containers, opts.BuildCache && len(opts.ExcludeLabels) == 0
}

func listImageCleanupCandidates(ctx context.Context, timeout time.Duration, includeUnused, containersWillBePruned bool) ([]ImageItem, []ImageItem, uint64, error) {
	return listImageCleanupCandidatesWithFilters(ctx, timeout, includeUnused, containersWillBePruned, Options{}, nil)
}

func listImageCleanupCandidatesWithFilters(ctx context.Context, timeout time.Duration, includeUnused, containersWillBePruned bool, opts Options, planned []ContainerItem) ([]ImageItem, []ImageItem, uint64, error) {
	args := []string{"image", "ls", "-a", "--no-trunc"}
	args = append(args, "--format", "{{json .}}")
	out, err := docker.Run(ctx, timeout, args...)
	if err != nil {
		return nil, nil, 0, err
	}

	rowsByID := make(map[string]imageRow)
	namesByID := make(map[string][]string)
	lineNum := 0
	for _, raw := range strings.Split(out, "\n") {
		lineNum++
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		var row imageRow
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			return nil, nil, 0, fmt.Errorf("clean: invalid line %d in docker image ls: %w", lineNum, err)
		}
		id := normalizeImageID(row.ID)
		if id == "" {
			continue
		}
		rowsByID[id] = row
		if name := imageName(row); name != "<dangling>" {
			namesByID[id] = appendUnique(namesByID[id], name)
		}
	}

	eligible, err := eligibleIDs(ctx, "image", slices.Collect(maps.Keys(rowsByID)), opts)
	if err != nil {
		return nil, nil, 0, err
	}
	filtered := !opts.Until.IsZero() || len(opts.ExcludeLabels) > 0
	referenced, err := referencedImageIDs(ctx, timeout, !containersWillBePruned || filtered, planned)
	if err != nil {
		return nil, nil, 0, err
	}

	dangling := make([]ImageItem, 0)
	unused := make([]ImageItem, 0)
	var total uint64
	for id, row := range rowsByID {
		if referenced[id] || (eligible != nil && !eligible[id]) {
			continue
		}
		sizeBytes, err := parseSizeToBytes(row.Size)
		if err != nil {
			return nil, nil, 0, fmt.Errorf("clean: invalid image size for %s: %w", shortenID(id), err)
		}
		item := ImageItem{FullID: id, ID: shortenID(id), Name: imageName(row), SizeBytes: sizeBytes, SizeLabel: strings.TrimSpace(row.Size)}
		if names := namesByID[id]; len(names) > 0 {
			item.Name = strings.Join(names, ", ")
		}
		if isDanglingImage(row) {
			dangling = append(dangling, item)
			total += sizeBytes
		} else if includeUnused {
			unused = append(unused, item)
			total += sizeBytes
		}
	}

	sortImageItems(dangling)
	sortImageItems(unused)
	return dangling, unused, total, nil
}

func referencedImageIDs(ctx context.Context, timeout time.Duration, includeStopped bool, planned []ContainerItem) (map[string]bool, error) {
	args := []string{"ps"}
	if includeStopped {
		args = append(args, "-a")
	}
	args = append(args, "-q")
	if includeStopped && len(planned) > 0 {
		args = append(args, "--no-trunc")
	}
	out, err := docker.Run(ctx, timeout, args...)
	if err != nil {
		return nil, err
	}
	containerIDs := strings.Fields(out)
	if includeStopped && len(planned) > 0 {
		removing := make(map[string]bool)
		for _, item := range planned {
			removing[item.FullID] = true
		}
		containerIDs = slices.DeleteFunc(containerIDs, func(id string) bool { return removing[id] })
	}
	result := make(map[string]bool)
	if len(containerIDs) == 0 {
		return result, nil
	}
	inspectArgs := append([]string{"container", "inspect", "--format", "{{.Image}}"}, containerIDs...)
	out, err = docker.Run(ctx, timeout, inspectArgs...)
	if err != nil {
		return nil, err
	}
	for _, id := range strings.Fields(out) {
		if normalized := normalizeImageID(id); normalized != "" {
			result[normalized] = true
		}
	}
	return result, nil
}

func normalizeImageID(id string) string {
	return strings.TrimPrefix(strings.TrimSpace(id), "sha256:")
}

func isDanglingImage(row imageRow) bool {
	return (row.Repository == "" || row.Repository == "<none>") && (row.Tag == "" || row.Tag == "<none>")
}

func imageName(row imageRow) string {
	if isDanglingImage(row) {
		return "<dangling>"
	}
	if row.Tag == "" || row.Tag == "<none>" {
		return row.Repository
	}
	return row.Repository + ":" + row.Tag
}

func appendUnique(items []string, value string) []string {
	for _, item := range items {
		if item == value {
			return items
		}
	}
	return append(items, value)
}

func sortImageItems(items []ImageItem) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].SizeBytes == items[j].SizeBytes {
			return items[i].Name < items[j].Name
		}
		return items[i].SizeBytes > items[j].SizeBytes
	})
}

func listStoppedContainers(ctx context.Context, timeout time.Duration) ([]ContainerItem, uint64, error) {
	return listStoppedContainersWithFilters(ctx, timeout, Options{})
}

func listStoppedContainersWithFilters(ctx context.Context, timeout time.Duration, opts Options) ([]ContainerItem, uint64, error) {
	args := []string{"ps", "-a", "--filter", "status=exited", "--filter", "status=dead", "--filter", "status=created", "--no-trunc", "--size"}
	args = append(args, "--format", "{{json .}}")
	out, err := docker.Run(ctx, timeout, args...)
	if err != nil {
		return nil, 0, err
	}

	items := make([]ContainerItem, 0)
	var total uint64
	lineNum := 0
	for _, raw := range strings.Split(out, "\n") {
		lineNum++
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}

		var row containerRow
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			return nil, 0, fmt.Errorf("clean: invalid line %d in docker ps: %w", lineNum, err)
		}

		sizeBytes, sizeLabel, err := parseContainerSize(row.Size)
		if err != nil {
			return nil, 0, fmt.Errorf("clean: invalid container size on line %d: %w", lineNum, err)
		}

		items = append(items, ContainerItem{
			FullID:    row.ID,
			ID:        shortenID(row.ID),
			Name:      strings.TrimSpace(row.Names),
			SizeBytes: sizeBytes,
			SizeLabel: sizeLabel,
		})
		total += sizeBytes
	}

	ids := make([]string, len(items))
	for i, item := range items {
		ids[i] = item.FullID
	}
	eligible, err := eligibleIDs(ctx, "container", ids, opts)
	if err != nil {
		return nil, 0, err
	}
	if eligible != nil {
		items = slices.DeleteFunc(items, func(item ContainerItem) bool {
			if eligible[item.FullID] {
				return false
			}
			total -= item.SizeBytes
			return true
		})
	}
	return items, total, nil
}

func getBuildCacheFromSystemDF(ctx context.Context, timeout time.Duration) (BuildCacheInfo, error) {
	out, err := docker.Run(ctx, timeout, "system", "df", "--format", "{{json .}}")
	if err != nil {
		return BuildCacheInfo{}, err
	}

	lineNum := 0
	for _, raw := range strings.Split(out, "\n") {
		lineNum++
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}

		var row struct {
			Type        string `json:"Type"`
			Reclaimable string `json:"Reclaimable"`
			Size        string `json:"Size"`
		}
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			return BuildCacheInfo{}, fmt.Errorf("clean: invalid line %d in docker system df: %w", lineNum, err)
		}

		if row.Type != "Build Cache" {
			continue
		}

		if fields := strings.Fields(row.Reclaimable); len(fields) > 0 {
			row.Size = fields[0]
		}
		sizeBytes, err := parseSizeToBytes(row.Size)
		if err != nil {
			return BuildCacheInfo{}, fmt.Errorf("clean: invalid build cache size on line %d: %w", lineNum, err)
		}

		return BuildCacheInfo{SizeBytes: sizeBytes, SizeLabel: strings.TrimSpace(row.Size), Available: true, Approx: true}, nil
	}

	return BuildCacheInfo{Available: false, Approx: true}, nil
}

func parseContainerSize(size string) (uint64, string, error) {
	trimmed := strings.TrimSpace(size)
	if trimmed == "" {
		return 0, "0B", nil
	}

	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return 0, "0B", nil
	}

	sizeLabel := fields[0]
	bytes, err := parseSizeToBytes(sizeLabel)
	if err != nil {
		return 0, "", err
	}

	return bytes, sizeLabel, nil
}

func parseReclaimedSpace(output string) (string, uint64) {
	lines := strings.Split(output, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "Total reclaimed space:") && !strings.HasPrefix(line, "Total:") {
			continue
		}

		parts := strings.Split(line, ":")
		if len(parts) < 2 {
			continue
		}
		value := strings.TrimSpace(parts[len(parts)-1])
		bytes, err := parseSizeToBytes(value)
		if err != nil {
			return value, 0
		}
		return value, bytes
	}

	return "", 0
}

func parseSizeToBytes(size string) (uint64, error) {
	return sizeutil.Parse(size)
}

func splitSize(value string) (string, string) {
	return sizeutil.Split(value)
}

func sizeUnitMultiplier(unit string) float64 {
	return sizeutil.UnitMultiplier(unit)
}

func shortenID(id string) string {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return "<unknown>"
	}
	if len(trimmed) <= 12 {
		return trimmed
	}
	return trimmed[:12] + "..."
}

func normalizeTimeout(timeout time.Duration) time.Duration {
	if timeout <= 0 {
		return defaultCleanTimeout
	}
	return timeout
}

func cleanupFilterArgs(opts Options) []string {
	filters := make([]string, 0, len(opts.ExcludeLabels)+1)
	if !opts.Until.IsZero() {
		filters = append(filters, "--filter", "until="+opts.Until.UTC().Format(time.RFC3339))
	}
	for _, label := range opts.ExcludeLabels {
		filters = append(filters, "--filter", "label!="+label)
	}
	return filters
}
