package docker

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

type ContainerInfo struct {
	ID     string `json:"-"`
	State  string `json:"-"`
	Name   string `json:"name"`
	Image  string `json:"image"`
	Status string `json:"status"`
	Ports  string `json:"ports"`
}

type ContainerFilters struct {
	Names    []string
	Images   []string
	Statuses []string
}

type dockerPSRow struct {
	ID     string
	State  string
	Names  string `json:"Names"`
	Image  string `json:"Image"`
	Status string `json:"Status"`
	Ports  string `json:"Ports"`
}

func ListRunningContainers(ctx context.Context) ([]ContainerInfo, error) {
	return ListRunningContainersWithFilters(ctx, ContainerFilters{})
}

func ListRunningContainersWithFilters(ctx context.Context, filters ContainerFilters) ([]ContainerInfo, error) {
	return listContainers(ctx, filters, false)
}

func ListAllContainers(ctx context.Context) ([]ContainerInfo, error) {
	return listContainers(ctx, ContainerFilters{}, true)
}

func listContainers(ctx context.Context, filters ContainerFilters, all bool) ([]ContainerInfo, error) {
	args := []string{"ps"}
	if all || len(filters.Statuses) > 0 {
		args = append(args, "-a", "--no-trunc")
	}
	args = appendFilterArgs(args, "name", filters.Names)
	args = appendFilterArgs(args, "ancestor", filters.Images)
	args = appendFilterArgs(args, "status", filters.Statuses)
	args = append(args, "--format", "{{json .}}")

	output, err := Run(ctx, 0, args...)
	if err != nil {
		return nil, err
	}

	results, err := parseDockerPSOutput(output)
	if err != nil {
		return nil, fmt.Errorf("docker: failed to parse docker ps output: %w", err)
	}

	return results, nil
}

func parseDockerPSOutput(output string) ([]ContainerInfo, error) {
	results := make([]ContainerInfo, 0)
	scanner := bufio.NewScanner(strings.NewReader(output))
	lineNum := 0

	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		var row dockerPSRow
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			return nil, fmt.Errorf("invalid line %d in docker ps: %w", lineNum, err)
		}

		results = append(results, ContainerInfo{
			ID:     row.ID,
			State:  row.State,
			Name:   row.Names,
			Image:  row.Image,
			Status: row.Status,
			Ports:  row.Ports,
		})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("error reading docker ps output: %w", err)
	}

	return results, nil
}
