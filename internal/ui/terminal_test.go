package ui

import (
	"context"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

func simulation(t *testing.T, keys ...tcell.Key) *terminal {
	t.Helper()
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Fini)
	s.SetSize(80, 24)
	keysIn := make(chan tcell.Event, len(keys))
	for _, key := range keys {
		keysIn <- tcell.NewEventKey(key, 0, 0)
	}
	close(keysIn)
	return &terminal{screen: s, ctx: t.Context(), events: keysIn, version: "test"}
}

func TestConfirm(t *testing.T) {
	for _, tc := range []struct {
		name string
		keys []tcell.Key
		want error
	}{
		{"default cancels", []tcell.Key{tcell.KeyEnter}, back},
		{"escape cancels", []tcell.Key{tcell.KeyDown, tcell.KeyEscape}, back},
		{"explicit confirmation", []tcell.Key{tcell.KeyDown, tcell.KeyEnter}, nil},
		{"interrupt quits", []tcell.Key{tcell.KeyCtrlC}, quit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			term := simulation(t, tc.keys...)
			if got := term.confirm("Stop api"); got != tc.want {
				t.Fatalf("got %v", got)
			}
		})
	}
	term := simulation(t, tcell.KeyDown, tcell.KeyEnter, tcell.KeyEscape)
	if err := term.confirm(strings.Repeat("x", 120)); err != back {
		t.Fatal("clipped target confirmed")
	}
}

func TestMenuAndNoColor(t *testing.T) {
	term := simulation(t, tcell.KeyDown, tcell.KeyEnter)
	p := page{title: "Home", rows: []line{{"One", normal}, {"Two", normal}}}
	if i, err := term.choose(&p); i != 1 || err != nil {
		t.Fatalf("selection %d: %v", i, err)
	}
	for _, mono := range []bool{false, true} {
		term.mono = mono
		term.render(&p)
		r, _, style, _ := term.screen.GetContent(2, 5)
		fg, _, _ := style.Decompose()
		if r != '❯' || (fg == tcell.ColorDefault) != mono {
			t.Fatalf("cursor %q, color %v", r, fg)
		}
	}
}

func TestCancelLoad(t *testing.T) {
	term := simulation(t, tcell.KeyEscape)
	_, err := load(term, "Docker", func(ctx context.Context) (string, error) {
		<-ctx.Done()
		return "", ctx.Err()
	})
	if err != back {
		t.Fatal(err)
	}
}
