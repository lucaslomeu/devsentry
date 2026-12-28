package status

import (
	"context"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Process struct {
	PID     int
	Command string
	RSS     uint64
}

func MemoryProcesses(ctx context.Context) ([]Process, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ps", "-ax", "-o", "pid=,rss=,comm=").Output()
	if err != nil {
		return nil, err
	}
	return parseProcesses(string(out)), nil
}

func parseProcesses(text string) []Process {
	var rows []Process
	for _, s := range strings.Split(text, "\n") {
		fields := strings.Fields(s)
		if len(fields) < 3 {
			continue
		}
		pid, err := strconv.Atoi(fields[0])
		if err != nil || pid <= 0 {
			continue
		}
		rss, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		rows = append(rows, Process{pid, filepath.Base(strings.Join(fields[2:], " ")), rss * 1024})
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].RSS > rows[j].RSS })
	return rows
}
