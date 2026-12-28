package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

const repo = "https://github.com/lucaslomeu/devsentry"

func versionParts(v string) []int {
	fields := strings.Split(strings.TrimPrefix(v, "v"), ".")
	if len(fields) != 3 {
		return nil
	}
	var result []int
	for _, field := range fields {
		n, err := strconv.Atoi(field)
		if err != nil || n < 0 || strconv.Itoa(n) != field {
			return nil
		}
		result = append(result, n)
	}
	return result
}

func latestVersion(ctx context.Context, client *http.Client) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/lucaslomeu/devsentry/releases/latest", nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GitHub returned %s", resp.Status)
	}
	var release struct {
		Tag string `json:"tag_name"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&release); err != nil {
		return "", err
	}
	if versionParts(release.Tag) == nil {
		return "", fmt.Errorf("unexpected release tag")
	}
	return release.Tag, nil
}

func (t *terminal) checkUpdates() error {
	tag, err := load(t, "Check for updates", func(ctx context.Context) (string, error) {
		return latestVersion(ctx, http.DefaultClient)
	})
	if err != nil {
		return err
	}
	message := "Development build"
	if current := versionParts(t.version); current != nil {
		message = "Up to date"
		if slices.Compare(current, versionParts(tag)) < 0 {
			message = "Update available"
		}
	}
	return t.show("Updates", []line{{message, good}, {"Installed   " + t.version, normal}, {"Latest      " + tag, accent}, {repo + "/releases/tag/" + tag, normal}})
}
