package clean

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"devsentry/internal/clierr"
	"devsentry/internal/docker"
)

// StorageRemoval identifies a single reference across the confirmation dialog.
// The normal clean command never uses this path or deletes volumes.
type StorageRemoval struct {
	kind, ref, identity string
}

func ReviewStorage(ctx context.Context, kind string, item docker.TopItem) (StorageRemoval, error) {
	target := StorageRemoval{kind: kind, ref: item.Name}
	if item.Name == "" || strings.HasPrefix(item.Name, "-") {
		return StorageRemoval{}, fmt.Errorf("invalid resource name")
	}
	switch kind {
	case "image":
		if !fullID.MatchString(normalizeImageID(item.ImageID)) {
			return StorageRemoval{}, fmt.Errorf("cannot verify the image ID")
		}
		target.identity = "sha256:" + normalizeImageID(item.ImageID)
		// A repository with no tag must never resolve implicitly to :latest.
		if !strings.Contains(lastPathPart(item.Name), ":") || item.Name == item.ImageID {
			target.ref = target.identity
		}
	case "volume":
		target.identity = item.VolumeIdentity
		if item.ImageID != "" {
			return StorageRemoval{}, fmt.Errorf("invalid volume selection")
		}
	default:
		return StorageRemoval{}, fmt.Errorf("invalid resource type")
	}
	identity, err := target.check(ctx)
	if err != nil {
		return StorageRemoval{}, err
	}
	target.identity = identity
	return target, nil
}

func lastPathPart(ref string) string {
	return ref[strings.LastIndexByte(ref, '/')+1:]
}

func (target StorageRemoval) check(ctx context.Context) (string, error) {
	var filter string
	var identity string
	switch target.kind {
	case "image":
		filter = "ancestor=" + target.identity
		identity = target.identity
	case "volume":
		filter = "volume=" + target.ref
	default:
		return "", fmt.Errorf("invalid storage selection")
	}
	// Include stopped containers. Removing their resources can break a restart.
	users, err := docker.Run(ctx, 0, "ps", "-a", "--filter", filter, "--format", "{{.Names}}")
	if err != nil {
		return "", err
	}
	if names := strings.Fields(users); len(names) > 0 {
		return "", fmt.Errorf("Cannot remove %s. Referenced by containers (including stopped) · %s", target.ref, strings.Join(names, ", "))
	}
	if target.kind == "image" {
		out, err := docker.Run(ctx, 0, "image", "inspect", "--format", `{"id":{{json .Id}},"tags":{{json .RepoTags}}}`, target.identity)
		if err != nil {
			return "", err
		}
		var image struct {
			ID   string
			Tags []string
		}
		if err = json.Unmarshal([]byte(out), &image); err != nil {
			return "", err
		}
		valid := slices.Contains(image.Tags, target.ref)
		if target.ref == target.identity {
			valid = len(image.Tags) == 0
		}
		if image.ID != target.identity || !valid {
			return "", fmt.Errorf("image reference changed, refresh and select it again")
		}
	} else {
		out, err := docker.Run(ctx, 0, "volume", "inspect", "--format", `{"name":{{json .Name}},"created":{{json .CreatedAt}},"driver":{{json .Driver}}}`, target.ref)
		if err != nil {
			return "", err
		}
		var volume struct{ Name, Created, Driver string }
		if err = json.Unmarshal([]byte(out), &volume); err != nil {
			return "", err
		}
		if volume.Name != target.ref || volume.Created == "" || volume.Driver == "" {
			return "", fmt.Errorf("cannot verify volume identity")
		}
		identity = volume.Driver + " " + volume.Created
		if target.identity != "" && identity != target.identity {
			return "", fmt.Errorf("volume changed, refresh and select it again")
		}
	}
	return identity, nil
}

func (target StorageRemoval) Remove(ctx context.Context) (string, error) {
	if target.identity == "" {
		return "", fmt.Errorf("review the resource before removal")
	}
	if _, err := target.check(ctx); err != nil {
		return "", err
	}
	args := []string{target.kind, "rm"}
	if target.kind == "image" {
		args = append(args, "--no-prune")
	}
	out, err := docker.Run(ctx, defaultCleanTimeout, append(args, target.ref)...)
	if err != nil {
		return "", clierr.Wrap(clierr.ErrMutation, err)
	}
	if target.kind == "image" && !strings.Contains(out, "Deleted:") {
		return "Removed image reference " + target.ref + ". Shared layers may remain.", nil
	}
	return "Removed " + target.kind + " " + target.ref, nil
}
