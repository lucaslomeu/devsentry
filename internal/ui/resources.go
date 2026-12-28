package ui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"devsentry/internal/clean"
	"devsentry/internal/docker"
	"devsentry/internal/size"
)

const (
	storageTitle = "Storage usage"
	cleanTitle   = "Clean resources"
	smartTitle   = "Smart clean"
)

type resourceList struct {
	entries []storageRow
	notice  string
}

func resources(ctx context.Context, title string) (resourceList, error) {
	var list resourceList
	if title == cleanTitle {
		plan, err := clean.BuildPlan(ctx, clean.Options{Timeout: 15 * time.Second, Individual: true})
		if err != nil {
			return list, err
		}
		for _, c := range plan.StoppedContainers {
			list.entries = append(list.entries, storageRow{"container", docker.TopItem{ContainerID: c.FullID, Name: c.Name, SizeLabel: c.SizeLabel, SizeBytes: c.SizeBytes}})
		}
		for _, im := range plan.DanglingImages {
			list.entries = append(list.entries, storageRow{"image", docker.TopItem{ImageID: im.FullID, Name: im.FullID, SizeLabel: im.SizeLabel, SizeBytes: im.SizeBytes}})
		}
		if b := plan.BuildCache; b.Available && b.SizeBytes > 0 {
			list.entries = append(list.entries, storageRow{"cache", docker.TopItem{Name: "Unused build cache", SizeBytes: b.SizeBytes, SizeLabel: b.SizeLabel}})
		}
		return list, nil
	}
	inv, err := docker.Storage(ctx)
	if err != nil {
		return list, err
	}
	if title != smartTitle {
		list.entries = storageRows(inv.TopResult)
		return list, nil
	}
	now := time.Now()
	// Docker exposes writable layer sizes only when ps --size is requested.
	if len(inv.Containers) > 0 {
		if plan, err := clean.BuildPlan(ctx, clean.Options{Containers: true}); err == nil {
			for _, c := range plan.StoppedContainers {
				for i := range inv.Containers {
					if inv.Containers[i].ID == c.FullID {
						inv.Containers[i].SizeLabel = c.SizeLabel
						inv.Containers[i].SizeBytes = c.SizeBytes
					}
				}
			}
		}
	}
	recent, err := clean.RecentImages(ctx, now)
	if err != nil {
		list.notice = "Image history unavailable · images skipped"
		inv.Images = nil
	}
	list.entries = smartEntries(inv, recent, now)
	bytes, available, err := clean.OldCache(ctx)
	if err != nil {
		list.notice += "  Cache scan unavailable"
	} else if available {
		list.entries = append(list.entries, storageRow{"cache", docker.TopItem{Name: "Unused build cache older than 30 days", SizeBytes: bytes, SizeLabel: size.Format(bytes)}})
	}
	return list, nil
}

func smartEntries(inv docker.Inventory, recent map[string]bool, now time.Time) []storageRow {
	cutoff := now.Add(-clean.SmartAge)
	var rows []storageRow
	for _, c := range inv.Containers {
		if !c.InactiveSince.IsZero() && c.InactiveSince.Before(cutoff) {
			label := c.SizeLabel
			if label == "" {
				label = "unknown"
			}
			rows = append(rows, storageRow{"container", docker.TopItem{ContainerID: c.ID, Name: c.Name, Project: c.Project, Since: c.InactiveSince, SizeLabel: label, SizeBytes: c.SizeBytes}})
		}
	}
	for _, im := range inv.Images {
		if len(im.Users) == 0 && !im.Since.IsZero() && im.Since.Before(cutoff) && !recent[im.ImageID] && !recent[im.Name] && !recent[strings.TrimSuffix(im.Name, ":latest")] {
			rows = append(rows, storageRow{"image", im})
		}
	}
	for _, v := range inv.Volumes {
		if len(v.Users) == 0 {
			rows = append(rows, storageRow{"volume", v})
		}
	}
	return rows
}

func (r storageRow) key() string {
	return r.kind + "\x00" + r.item.Name + "\x00" + r.item.ImageID + r.item.ContainerID
}
func totalLabel(entries []storageRow) string {
	var total uint64
	unknown := false
	seen := map[string]bool{}
	for _, r := range entries {
		if id := r.item.ImageID; id != "" {
			if seen[id] {
				continue
			}
			seen[id] = true
		}
		if r.item.SizeLabel == "unknown" {
			unknown = true
		} else {
			total += r.item.SizeBytes
		}
	}
	label := size.Format(total)
	if unknown {
		label += " + unknown"
	}
	return fmt.Sprintf("%d selected · ~%s", len(entries), label)
}

type selection struct {
	entries []storageRow
	marked  map[string]bool
	grouped bool
	notice  string
}

func (s *selection) selected() []storageRow {
	var result []storageRow
	for _, r := range s.entries {
		if s.marked[r.key()] {
			result = append(result, r)
		}
	}
	return result
}

func (s *selection) rebuild(p *page) {
	p.rows = nil
	for _, r := range s.entries {
		state, box, style := "Unused", "[ ]", warn
		if r.kind == "container" {
			state = "Stopped"
		}
		if len(r.item.Users) > 0 {
			state, box, style = "In use", "[–]", muted
			if r.item.Running {
				state, style = "Running", good
			}
		} else if s.marked[r.key()] {
			box, style = "[x]", accent
		}
		name := r.item.Name
		if r.item.Project != "" {
			name = r.item.Project + " / " + name
		}
		if p.title == smartTitle && !r.item.Since.IsZero() {
			name += fmt.Sprintf(" · %dd", int(time.Since(r.item.Since).Hours()/24))
		}
		if len(r.item.Users) > 0 {
			name += " · " + strings.Join(r.item.Users, ", ")
		}
		p.rows = append(p.rows, line{fmt.Sprintf("%s %-7s %-9s %-9s %s", box, state, r.kind, r.item.SizeLabel, name), style})
	}
	p.footer = totalLabel(s.selected())
	p.hint = "Space Mark  Enter Review  / Find  g Group  r Reload  Esc Back"
	if s.grouped {
		p.hint = "Space Mark  Enter Review  / Find  g Size order  r Reload  Esc Back"
	}
	p.header = nil
	if p.title == smartTitle {
		p.header = append(p.header, line{"30d+ since stop, image creation/tag or cache use · unused volumes of any age", warn})
	}
	if s.notice != "" {
		p.header = append(p.header, line{s.notice, warn})
	}
}
func (s *selection) bind(p *page) {
	p.searchable = true
	p.storage = true
	p.toggle = func(i int) {
		r := s.entries[i]
		if len(r.item.Users) > 0 {
			p.footer = totalLabel(s.selected()) + " · Protected by " + strings.Join(r.item.Users, ", ")
			return
		}
		key := r.key()
		if s.marked[key] {
			delete(s.marked, key)
		} else {
			s.marked[key] = true
		}
		s.rebuild(p)
	}
	original := append([]storageRow(nil), s.entries...)
	p.group = func() {
		s.grouped = !s.grouped
		if s.grouped {
			sort.SliceStable(s.entries, func(i, j int) bool { return s.entries[i].item.Project < s.entries[j].item.Project })
		} else {
			copy(s.entries, original)
		}
		s.rebuild(p)
	}
	s.rebuild(p)
}
