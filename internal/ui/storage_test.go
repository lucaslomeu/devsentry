package ui

import (
	"strings"
	"testing"

	"devsentry/internal/docker"
	"github.com/gdamore/tcell/v2"
)

func TestStorageReview(t *testing.T) {
	entries := storageRows(docker.TopResult{
		Images:  []docker.TopItem{{Name: "api:latest", SizeLabel: "1GB"}},
		Volumes: []docker.TopItem{{Name: "finance_db_data", SizeLabel: "80MB"}},
	})
	p := page{title: storageTitle}
	s := selection{entries: entries, marked: map[string]bool{}}
	s.bind(&p)
	term := simulation(t, tcell.KeyDown, tcell.KeyEnter)
	index, err := term.choose(&p)
	if err != nil || index != 1 || entries[index].kind != "volume" || !strings.Contains(p.rows[index].text, "finance_db_data") {
		t.Fatalf("selection %d: %v", index, err)
	}
	for _, tc := range []struct {
		name  string
		entry storageRow
		keys  []tcell.Key
		want  error
	}{
		{"image cancels by default", entries[0], []tcell.Key{tcell.KeyEnter}, back},
		{"image remove", entries[0], []tcell.Key{tcell.KeyDown, tcell.KeyEnter}, nil},
		{"volume defaults to cancel twice", entries[1], []tcell.Key{tcell.KeyDown, tcell.KeyEnter, tcell.KeyEnter}, back},
		{"volume explicit twice", entries[1], []tcell.Key{tcell.KeyDown, tcell.KeyEnter, tcell.KeyDown, tcell.KeyEnter}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			term := simulation(t, tc.keys...)
			if err := term.confirmStorage(tc.entry); err != tc.want {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestStorageTooSmallForWarning(t *testing.T) {
	term := simulation(t, tcell.KeyDown, tcell.KeyEnter, tcell.KeyDown, tcell.KeyEnter, tcell.KeyEscape)
	term.screen.(tcell.SimulationScreen).SetSize(36, 10)
	if err := term.confirmStorage(storageRow{"volume", docker.TopItem{Name: strings.Repeat("x", 80)}}); err != back {
		t.Fatal("approved without full warning")
	}
}
