package ui

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"devsentry/internal/docker"
	"github.com/gdamore/tcell/v2"
)

func TestSearchAndGroupKeepMarkedIDs(t *testing.T) {
	s := selection{marked: map[string]bool{}, entries: []storageRow{
		{"image", docker.TopItem{Name: "api:v1", Project: "z", ImageID: "one", SizeBytes: 1024}},
		{"image", docker.TopItem{Name: "api:v2", Project: "z", ImageID: "one", SizeBytes: 1024}},
		{"volume", docker.TopItem{Name: "db", Project: "a", Users: []string{"db-container"}}},
	}}
	for _, bg := range []tcell.Color{tcell.ColorWhite, tcell.ColorBlack} {
		term := simulation(t)
		term.screen.SetStyle(tcell.StyleDefault.Background(bg))
		ch := make(chan tcell.Event, 20)
		for _, k := range " j /db\r g\r" {
			key := tcell.KeyRune
			if k == '\r' {
				key = tcell.KeyEnter
			}
			ch <- tcell.NewEventKey(key, k, 0)
		}
		close(ch)
		term.events = ch
		p := page{title: storageTitle}
		s.marked = map[string]bool{}
		s.grouped = false
		s.bind(&p)
		i, err := term.choose(&p)
		if err != nil || s.entries[i].item.Name != "db" || len(s.selected()) != 2 || !strings.Contains(p.footer, "1.0KiB") {
			t.Fatalf("selection %d %v %s %v", i, s.selected(), p.footer, err)
		}
		r, _, style, _ := term.screen.GetContent(2, 4)
		_, _, attrs := style.Decompose()
		if r != '❯' || attrs&tcell.AttrBold == 0 {
			t.Fatalf("missing selected row on %v", bg)
		}
		s.entries = []storageRow{s.entries[1], s.entries[2], s.entries[0]}
	}
}

func TestSmartCutoffs(t *testing.T) {
	now := time.Now()
	old := now.Add(-31 * 24 * time.Hour)
	inv := docker.Inventory{TopResult: docker.TopResult{
		Images:  []docker.TopItem{{Name: "old", Since: old}, {Name: "recent", Since: now}, {Name: "used", Since: old, Users: []string{"other"}}, {Name: "event:latest", Since: old}},
		Volumes: []docker.TopItem{{Name: "detached", Since: now}, {Name: "db", Users: []string{"stopped"}}}},
		Containers: []docker.Workload{{InactiveSince: old}, {InactiveSince: now}, {}},
	}
	rows := smartEntries(inv, map[string]bool{"event": true}, now)
	if len(rows) != 3 || rows[0].kind != "container" || rows[1].item.Name != "old" || rows[2].item.Name != "detached" {
		t.Fatalf("unexpected candidates: %+v", rows)
	}
}

type releaseTransport struct{}

func (releaseTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"tag_name":"v1.10.2"}`))}, nil
}

func TestUpdateCheck(t *testing.T) {
	tag, err := latestVersion(t.Context(), &http.Client{Transport: releaseTransport{}})
	if err != nil || versionParts(tag)[1] != 10 || versionParts("dev") != nil {
		t.Fatal(tag, err)
	}
}
