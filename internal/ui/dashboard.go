package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"devsentry/internal/docker"
	"devsentry/internal/size"
	"devsentry/internal/status"
)

func usage(label string, used, total uint64) line {
	if total == 0 {
		return line{label + "    unavailable", muted}
	}
	return meter(label, float64(used)/float64(total), size.Format(used)+" / "+size.Format(total))
}

func meter(label string, fraction float64, detail string) line {
	f := min(fraction, 1)
	color := good
	if f >= .90 {
		color = danger
	} else if f >= .75 {
		color = warn
	}
	n := int(f * 14)
	bar := strings.Repeat("█", n) + strings.Repeat("░", 14-n)
	return line{fmt.Sprintf("%-8s %s %3.0f%%   %s", label, bar, f*100, detail), color}
}

func system(ctx context.Context) (status.Status, error) {
	return status.GetStatus(ctx, status.Options{Timeout: 4 * time.Second})
}

func metrics(s status.Status) []line {
	cpu := line{fmt.Sprintf("CPU      %.2f load (1m)   %d cores", s.CPU.Load1, s.CPU.Cores), normal}
	if s.CPU.UsagePercent != nil {
		cpu = meter("CPU", *s.CPU.UsagePercent/100, fmt.Sprintf("%d cores", s.CPU.Cores))
	}
	return []line{
		cpu,
		usage("Memory", s.Memory.UsedBytes, s.Memory.TotalBytes),
		usage("Disk", s.Disk.UsedBytes, s.Disk.TotalBytes),
	}
}

func dashboard(ctx context.Context) ([]line, error) {
	var lines []line
	s, err := status.GetStatus(ctx, status.Options{Timeout: 2 * time.Second, Dashboard: true})
	if err == nil {
		lines = metrics(s)
	} else {
		lines = []line{{"System metrics unavailable", warn}}
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	running, err := docker.ListRunningContainers(ctx)
	if err != nil {
		lines = append(lines, line{"Docker   ● Unavailable", warn})
	} else {
		lines = append(lines, line{fmt.Sprintf("Docker   ● Running   %d active containers", len(running)), good})
	}
	return append(lines, line{"Quick actions", accent}), nil
}

func (t *terminal) home() error {
	actions := []struct {
		name string
		open func() error
	}{
		{"Docker overview", t.overview},
		{"Containers", t.containers},
		{"Storage usage", t.storage},
		{"Clean resources", t.cleanup},
		{"Smart clean", t.smartClean},
		{"Compose projects", t.projects},
		{"Ports & processes", t.ports},
		{"Memory by process", t.processes},
		{"System status", t.status},
		{"Check for updates", t.checkUpdates},
		{"Exit", func() error { return quit }},
	}
	p := page{title: "Home", home: true}
	for _, a := range actions {
		p.rows = append(p.rows, line{a.name, normal})
	}
	for {
		header, err := load(t, "Home", dashboard)
		if err != nil && err != back {
			return err
		}
		p.header = header
		i, err := t.watch(&p, 3*time.Second, func(ctx context.Context) func(*page) {
			header, _ := dashboard(ctx)
			return func(p *page) { p.header = header }
		})
		if err != nil {
			return nil
		}
		if i < 0 {
			continue
		}
		err = actions[i].open()
		if errors.Is(err, quit) {
			return quit
		}
		if err != nil && !errors.Is(err, back) {
			if t.show("Error", []line{{err.Error(), danger}}) == quit {
				return quit
			}
		}
	}
}

func (t *terminal) status() error {
	s, err := load(t, "System status", system)
	if err != nil {
		return err
	}
	rows := []line{{s.CPU.Model, accent}}
	rows = append(rows, metrics(s)...)
	rows = append(rows, line{fmt.Sprintf("Load (1m, 5m, 15m)    %.2f   %.2f   %.2f", s.CPU.Load1, s.CPU.Load5, s.CPU.Load15), normal})
	for _, note := range s.Notes {
		rows = append(rows, line{note, normal})
	}
	rows = append(rows, line{}, line{"Processes", accent})
	for _, proc := range s.Processes {
		rows = append(rows, line{fmt.Sprintf("%-22s %d", proc.Name, proc.Count), normal})
	}
	return t.show("System status", rows)
}

func (t *terminal) ports() error {
	ports, err := load(t, "Ports & processes", status.Listeners)
	if err != nil {
		return err
	}
	p := page{title: "Ports & processes", searchable: true, header: []line{{"TCP      Process             PID       User", accent}}, hint: "/ Find   Enter Review SIGTERM   Esc Back"}
	display := func(values []status.PortInfo) {
		ports = values
		p.rows = nil
		for _, port := range ports {
			p.rows = append(p.rows, line{fmt.Sprintf("%-7d  %-18s  %-8d  %s", port.Port, port.Command, port.PID, port.User), normal})
		}
		p.footer = "TCP listeners · " + time.Now().Format("15:04:05")
	}
	display(ports)
	i, err := t.watch(&p, 2*time.Second, func(ctx context.Context) func(*page) {
		values, err := status.Listeners(ctx)
		return func(p *page) {
			if err != nil {
				p.footer = "Refresh failed · showing previous sample"
				return
			}
			display(values)
		}
	})
	if err != nil {
		return err
	}
	port := ports[i]
	if err = t.confirm(fmt.Sprintf("Send SIGTERM to %s (PID %d, TCP %d)", port.Command, port.PID, port.Port)); err != nil {
		return err
	}
	if err = status.TerminateListener(t.ctx, port); err != nil {
		return err
	}
	return t.show("Ports & processes", []line{{fmt.Sprintf("SIGTERM sent to PID %d", port.PID), good}})
}

func (t *terminal) overview() error {
	s, err := load(t, "Docker overview", docker.GetSummary)
	if err != nil {
		return err
	}
	return t.show("Docker overview", []line{
		{fmt.Sprintf("Running      %d containers", s.ContainersRunning), good},
		{fmt.Sprintf("Stopped      %d containers", s.ContainersStopped), normal},
		{},
		{fmt.Sprintf("Images       %-6d %s", s.Images, s.ImagesSize), normal},
		{fmt.Sprintf("Volumes      %-6d %s", s.Volumes, s.VolumesSize), normal},
		{fmt.Sprintf("Build cache  %-6d %s", s.BuildCache, s.BuildCacheSize), normal},
	})
}

func (t *terminal) processes() error {
	items, err := load(t, "Memory by process", status.MemoryProcesses)
	if err != nil {
		return err
	}
	p := page{title: "Memory by process", readOnly: true, header: []line{{"Resident memory    PID     Process", accent}}}
	display := func(items []status.Process) {
		p.rows = nil
		for _, item := range items {
			p.rows = append(p.rows, line{fmt.Sprintf("%12s  %7d   %s", size.Format(item.RSS), item.PID, item.Command), normal})
		}
		p.footer = "Sorted by RSS · " + time.Now().Format("15:04:05")
	}
	display(items)
	_, err = t.watch(&p, 3*time.Second, func(ctx context.Context) func(*page) {
		values, err := status.MemoryProcesses(ctx)
		return func(p *page) {
			if err != nil {
				p.footer = "Refresh failed"
				return
			}
			display(values)
		}
	})
	return err
}
