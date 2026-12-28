package docker

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

const ProjectLabel = "com.docker.compose.project"

type Workload struct {
	ContainerInfo
	SizeLabel                 string
	SizeBytes                 uint64
	ImageID, Project, Service string
	Volumes                   []string
	InactiveSince             time.Time
	OneOff                    bool
}

// Inspect only fields needed for ownership and age. Never collect environment
// variables or execute a project's local Compose configuration.
func inspectRows[T any](ctx context.Context, kind, format string, ids []string) ([]T, error) {
	var rows []T
	for len(ids) > 0 {
		n := min(len(ids), 75)
		args := []string{kind, "inspect", "--format", format}
		out, err := Run(ctx, 0, append(args, ids[:n]...)...)
		if err != nil {
			return nil, err
		}
		lines := strings.Split(strings.TrimSpace(out), "\n")
		if len(lines) != n {
			return nil, fmt.Errorf("incomplete %s inventory, refresh and retry", kind)
		}
		for _, line := range lines {
			var row T
			if err := json.Unmarshal([]byte(line), &row); err != nil {
				return nil, fmt.Errorf("invalid %s metadata: %w", kind, err)
			}
			rows = append(rows, row)
		}
		ids = ids[n:]
	}
	return rows, nil
}

func Workloads(ctx context.Context) ([]Workload, error) {
	containers, err := ListAllContainers(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(containers))
	for i, c := range containers {
		ids[i] = c.ID
	}
	type details struct {
		ID, Image string
		Labels    map[string]string
		Created   time.Time
		State     struct {
			Status     string
			FinishedAt time.Time
		}
		Mounts []struct{ Type, Name string }
	}
	rows, err := inspectRows[details](ctx, "container", `{"id":{{json .Id}},"image":{{json .Image}},"labels":{{json (index .Config "Labels")}},"created":{{json .Created}},"state":{{json .State}},"mounts":{{json .Mounts}}}`, ids)
	if err != nil {
		return nil, err
	}
	var result []Workload
	for i, row := range rows {
		if row.ID != ids[i] || row.Image == "" || row.State.Status == "" {
			return nil, fmt.Errorf("container changed, refresh and retry")
		}
		w := Workload{ContainerInfo: containers[i], ImageID: row.Image, Project: row.Labels[ProjectLabel], Service: row.Labels["com.docker.compose.service"], OneOff: strings.EqualFold(row.Labels["com.docker.compose.oneoff"], "true")}
		w.State = row.State.Status
		switch w.State {
		case "exited", "dead":
			w.InactiveSince = row.State.FinishedAt
		case "created":
			w.InactiveSince = row.Created
		}
		for _, m := range row.Mounts {
			if m.Type == "volume" && m.Name != "" {
				w.Volumes = append(w.Volumes, m.Name)
			}
		}
		result = append(result, w)
	}
	return result, nil
}

type Inventory struct {
	TopResult
	Containers []Workload
}

func Storage(ctx context.Context) (Inventory, error) {
	top, err := GetTop(ctx, TopOptions{Limit: math.MaxInt, IncludeAnonymousVolumes: true})
	if err != nil {
		return Inventory{}, err
	}
	containers, err := Workloads(ctx)
	if err != nil {
		return Inventory{}, err
	}
	var imageIDs, names []string
	for _, im := range top.Images {
		imageIDs = append(imageIDs, im.ImageID)
	}
	for _, v := range top.Volumes {
		names = append(names, v.Name)
	}
	slices.Sort(imageIDs)
	imageIDs = slices.Compact(imageIDs)
	type imageMeta struct {
		ID       string
		Created  time.Time
		Metadata struct{ LastTagTime time.Time }
		Labels   map[string]string
	}
	images, err := inspectRows[imageMeta](ctx, "image", `{"id":{{json .Id}},"created":{{json .Created}},"metadata":{{json (index . "Metadata")}},"labels":{{json (index .Config "Labels")}}}`, imageIDs)
	if err != nil {
		return Inventory{}, err
	}
	byID := map[string]imageMeta{}
	for _, im := range images {
		byID[im.ID] = im
	}
	for i := range top.Images {
		item := &top.Images[i]
		meta, ok := byID[item.ImageID]
		if !ok {
			return Inventory{}, fmt.Errorf("image inventory changed, refresh and retry")
		}
		item.Project = meta.Labels[ProjectLabel]
		item.Since = meta.Created
		if meta.Metadata.LastTagTime.After(item.Since) {
			item.Since = meta.Metadata.LastTagTime
		}
	}
	type volumeMeta struct {
		Name, Driver, Created string
		Labels                map[string]string
	}
	volumes, err := inspectRows[volumeMeta](ctx, "volume", `{"name":{{json .Name}},"driver":{{json .Driver}},"created":{{json (index . "CreatedAt")}},"labels":{{json (index . "Labels")}}}`, names)
	if err != nil {
		return Inventory{}, err
	}
	for i, v := range volumes {
		item := &top.Volumes[i]
		if v.Name != item.Name {
			return Inventory{}, fmt.Errorf("volume inventory changed, refresh and retry")
		}
		item.Project = v.Labels[ProjectLabel]
		item.Since, _ = time.Parse(time.RFC3339, v.Created)
		item.VolumeIdentity = v.Driver + " " + v.Created
	}
	for _, items := range [][]TopItem{top.Images, top.Volumes} {
		for i := range items {
			item := &items[i]
			for _, c := range containers {
				if c.ImageID == item.ImageID || (item.ImageID == "" && slices.Contains(c.Volumes, item.Name)) {
					item.Users = append(item.Users, c.Name)
					item.Running = item.Running || c.State == "running"
					if item.Project == "" {
						item.Project = c.Project
					}
				}
			}
		}
	}
	return Inventory{top, containers}, nil
}
