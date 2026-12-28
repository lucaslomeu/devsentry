package ui

import (
	"context"
	"fmt"
	"strings"

	"devsentry/internal/clean"
	"devsentry/internal/docker"
)

type storageRow struct {
	kind string
	item docker.TopItem
}

func storageRows(top docker.TopResult) []storageRow {
	var entries []storageRow
	for _, im := range top.Images {
		entries = append(entries, storageRow{"image", im})
	}
	for _, v := range top.Volumes {
		entries = append(entries, storageRow{"volume", v})
	}
	return entries
}

func (t *terminal) storage() error    { return t.manage(storageTitle) }
func (t *terminal) cleanup() error    { return t.manage(cleanTitle) }
func (t *terminal) smartClean() error { return t.manage(smartTitle) }

func (t *terminal) manage(title string) error {
	cursor := 0
	for {
		list, err := load(t, title, func(ctx context.Context) (resourceList, error) { return resources(ctx, title) })
		if err != nil {
			return err
		}
		s := selection{entries: list.entries, marked: map[string]bool{}, notice: list.notice}
		p := page{title: title, cursor: max(0, min(cursor, len(list.entries)-1))}
		s.bind(&p)
		for {
			i, err := t.choose(&p)
			if err != nil {
				return err
			}
			cursor = p.cursor
			if i < 0 {
				break
			}
			items := s.selected()
			if len(items) == 0 {
				items = []storageRow{s.entries[i]}
			}
			if users := items[0].item.Users; len(users) > 0 {
				if t.show("Protected", []line{{"Used by " + strings.Join(users, ", "), warn}}) == quit {
					return quit
				}
				continue
			}
			err = t.removeSelection(title, items)
			if err == back {
				continue
			}
			if err != nil {
				return err
			}
			break
		}
	}
}

type operation func(context.Context) (string, error)

func prepare(ctx context.Context, title string, entries []storageRow) ([]operation, error) {
	var ops []operation
	for _, r := range entries {
		if len(r.item.Users) != 0 {
			return nil, fmt.Errorf("%s is in use", r.item.Name)
		}
		switch r.kind {
		case "image", "volume":
			target, err := clean.ReviewStorage(ctx, r.kind, r.item)
			if err != nil {
				return nil, err
			}
			ops = append(ops, target.Remove)
		case "cache", "container":
			ops = append(ops, func(ctx context.Context) (string, error) {
				if title == smartTitle {
					if r.kind == "cache" {
						return clean.RemoveOldCache(ctx)
					}
					return clean.RemoveInactive(ctx, r.item)
				}
				return clean.Remove(ctx, clean.Target{Kind: r.kind, ID: r.item.ContainerID})
			})
		default:
			return nil, fmt.Errorf("unsupported resource")
		}
	}
	return ops, nil
}

func (t *terminal) removeSelection(title string, items []storageRow) error {
	ops, err := load(t, "Check usage", func(ctx context.Context) ([]operation, error) { return prepare(ctx, title, items) })
	if err == back || err == quit {
		return err
	}
	if err != nil {
		return t.show("Removal blocked", []line{{err.Error(), warn}})
	}
	if len(items) == 1 {
		if err = t.confirmStorage(items[0]); err != nil {
			return err
		}
	} else {
		var preview []line
		for _, r := range items {
			style := normal
			if r.kind == "volume" {
				style = danger
			}
			preview = append(preview, line{r.kind + "  " + r.item.SizeLabel + "  " + r.item.Name, style})
		}
		if _, err = t.choose(&page{title: "Review removal", rows: preview, footer: totalLabel(items), readOnly: true, review: true}); err != nil {
			return err
		}
		if err = t.confirm(fmt.Sprintf("Remove %d selected resources", len(items))); err != nil {
			return err
		}
		for _, r := range items {
			if r.kind == "volume" {
				if err = t.confirmVolume(r); err != nil {
					return err
				}
			}
		}
	}
	var report []line
	for i, op := range ops {
		result, err := load(t, fmt.Sprintf("Removing %d / %d", i+1, len(ops)), op)
		if err == quit {
			return err
		}
		if err != nil {
			message := err.Error()
			if err == back {
				message = "Interrupted · check the refreshed list for changes"
			}
			report = append(report, line{items[i].item.Name + " · " + message, danger}, line{fmt.Sprintf("%d remaining items skipped", len(ops)-i-1), warn})
			break
		}
		report = append(report, line{result, good})
	}
	if t.show("Cleanup report", report) == quit {
		return quit
	}
	return nil
}

func (t *terminal) confirmVolume(r storageRow) error {
	_, err := t.choose(&page{title: "Final confirmation", confirm: true, header: []line{{r.item.Name, accent}, {"All volume data will be permanently deleted.", danger}}, rows: []line{{"Cancel", normal}, {"Delete all volume data", danger}}})
	return err
}

func (t *terminal) confirmStorage(entry storageRow) error {
	p := page{
		title:   "Remove " + entry.kind,
		confirm: true,
		header:  []line{{entry.item.Name, accent}, {"Listed size · " + entry.item.SizeLabel, normal}},
		rows:    []line{{"Cancel", normal}, {"Remove " + entry.kind, danger}},
	}
	if entry.kind == "volume" {
		p.header = append(p.header, line{"All data in this volume will be permanently deleted.", danger})
	} else if entry.kind == "container" {
		p.header = append(p.header, line{"The writable container layer will be lost.", danger})
	} else if entry.kind == "image" {
		p.header = append(p.header, line{"Other tags and shared layers may remain.", muted})
	}
	if _, err := t.choose(&p); err != nil {
		return err
	}
	if entry.kind == "volume" {
		return t.confirmVolume(entry)
	}
	return nil
}
