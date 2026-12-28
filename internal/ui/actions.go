package ui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"devsentry/internal/docker"
)

func (t *terminal) containers() error { return t.containerList("") }

func containerRows(items []docker.Workload, stats map[string]docker.Usage) []line {
	var rows []line
	for _, c := range items {
		style := muted
		if c.State == "running" {
			style = good
		}
		if strings.Contains(c.Status, "unhealthy") {
			style = danger
		}
		cpu, mem := "–", "–"
		if sample, ok := stats[c.Name]; ok {
			cpu, mem = sample.CPUPerc, sample.MemUsage
		}
		rows = append(rows, line{fmt.Sprintf("%-10s %7s %10s  %s  %s", c.State, cpu, mem, c.Name, c.Image), style})
	}
	return rows
}

func (t *terminal) containerList(project string) error {
	for {
		items, err := load(t, "Containers", docker.Workloads)
		if err != nil {
			return err
		}
		if project != "" {
			items = slices.DeleteFunc(items, func(c docker.Workload) bool { return c.Project != project })
		}
		p := page{title: "Containers", searchable: true, header: []line{{"  State          CPU        RAM  Name  Image", accent}}, rows: containerRows(items, nil), hint: "↑↓ Move  Enter Manage  / Find  Esc Back", footer: "Sampling CPU and memory…"}
		i, err := t.watch(&p, 3*time.Second, func(ctx context.Context) func(*page) {
			stats, err := docker.Stats(ctx)
			return func(p *page) {
				if err != nil {
					p.footer = "Metrics unavailable"
					return
				}
				p.rows = containerRows(items, stats)
				p.footer = "CPU and memory · " + time.Now().Format("15:04:05")
			}
		})
		if err != nil {
			return err
		}
		c := items[i]
		options := page{title: c.Name, header: []line{{c.Image, normal}, {c.Status, normal}, {c.Ports, muted}}, rows: []line{{"Live logs", normal}}}
		switch c.State {
		case "running":
			options.rows = append(options.rows, line{"restart", warn}, line{"stop", danger})
		case "created", "exited":
			options.rows = append(options.rows, line{"start", good})
		}
		j, err := t.choose(&options)
		if err == back {
			continue
		}
		if err != nil {
			return err
		}
		if j == 0 {
			if err = t.logs(c); err == quit {
				return quit
			}
			continue
		}
		action := options.rows[j].text
		if err = t.confirm(action + " " + c.Name); err == back {
			continue
		} else if err != nil {
			return err
		}
		_, err = load(t, action, func(ctx context.Context) (string, error) { return docker.ContainerAction(ctx, action, c.ID) })
		if err != nil {
			return err
		}
	}
}

func (t *terminal) logs(c docker.Workload) error {
	ctx, cancel := context.WithCancel(t.ctx)
	defer cancel()
	updates := make(chan func(*page))
	p := page{title: "Logs · " + c.Name, readOnly: true, follow: true, updates: updates, hint: "↑ Pause   End Follow   Esc Back", footer: "Following · last 500 lines"}
	go func() {
		defer close(updates)
		lines := make(chan string, 128)
		end := make(chan error, 1)
		go func() {
			end <- docker.FollowLogs(ctx, c.ID, func(s string) {
				select {
				case lines <- s:
				case <-ctx.Done():
				}
			})
			close(lines)
		}()
		tick := time.NewTicker(120 * time.Millisecond)
		defer tick.Stop()
		var batch []line
		for {
			select {
			case <-ctx.Done():
				return
			case text, ok := <-lines:
				if ok {
					if len(text) > 4096 {
						text = text[:4096] + "…"
					}
					batch = append(batch, line{text, normal})
					if len(batch) < 128 {
						continue
					}
				} else {
					lines = nil
				}
			case <-tick.C:
				if len(batch) == 0 {
					continue
				}
			}
			next := batch
			batch = nil
			done := lines == nil
			var err error
			if done {
				err = <-end
			}
			select {
			case <-ctx.Done():
				return
			case updates <- func(p *page) {
				p.rows = append(p.rows, next...)
				if len(p.rows) > 500 {
					p.rows = p.rows[len(p.rows)-500:]
				}
				if done {
					p.footer = "Stream ended"
					if err != nil {
						p.footer = err.Error()
					}
				}
			}:
			}
			if done {
				return
			}
		}
	}()
	_, err := t.choose(&p)
	return err
}

func (t *terminal) projects() error {
	for {
		items, err := load(t, "Compose projects", docker.Workloads)
		if err != nil {
			return err
		}
		projects := map[string][]docker.Workload{}
		var names []string
		for _, w := range items {
			if w.Project == "" || w.Service == "" || w.OneOff {
				continue
			}
			if _, ok := projects[w.Project]; !ok {
				names = append(names, w.Project)
			}
			projects[w.Project] = append(projects[w.Project], w)
		}
		slices.Sort(names)
		p := page{title: "Compose projects", searchable: true, hint: "Enter Manage   / Find   Esc Back"}
		for _, name := range names {
			group := projects[name]
			running := len(docker.ProjectTargets(group, name, "stop"))
			p.rows = append(p.rows, line{fmt.Sprintf("%d/%d running   %s", running, len(group), name), normal})
		}
		i, err := t.choose(&p)
		if err != nil {
			return err
		}
		project := names[i]
		sub := page{title: project, rows: []line{{"View containers", normal}}}
		actions := []string{""}
		for _, action := range []string{"start", "stop", "restart"} {
			ids := docker.ProjectTargets(items, project, action)
			if len(ids) > 0 {
				actions = append(actions, action)
				sub.rows = append(sub.rows, line{fmt.Sprintf("%s · %d containers", action, len(ids)), warn})
			}
		}
		j, err := t.choose(&sub)
		if err == back {
			continue
		}
		if err != nil {
			return err
		}
		if j == 0 {
			if err = t.containerList(project); err != back {
				return err
			}
			continue
		}
		action := actions[j]
		ids := docker.ProjectTargets(items, project, action)
		review := page{title: project, readOnly: true, review: true}
		for _, w := range projects[project] {
			if slices.Contains(ids, w.ID) {
				review.rows = append(review.rows, line{action + "  " + w.Name + " · " + w.State, warn})
			}
		}
		if _, err = t.choose(&review); err == back {
			continue
		} else if err != nil {
			return err
		}
		if err = t.confirm(fmt.Sprintf("%s %d in %s", action, len(ids), project)); err == back {
			continue
		} else if err != nil {
			return err
		}
		if _, err = load(t, action, func(ctx context.Context) (string, error) { return docker.RunProject(ctx, project, action, ids) }); err != nil {
			return err
		}
	}
}
