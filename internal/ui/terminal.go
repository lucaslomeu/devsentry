// Package ui provides the interactive terminal. Command output and pipes never
// initialize the screen or change terminal modes.
package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

type terminal struct {
	screen  tcell.Screen
	events  <-chan tcell.Event
	ctx     context.Context
	version string
	mono    bool
}

var quit = errors.New("quit")
var back = errors.New("back")

var (
	normal = tcell.StyleDefault
	accent = normal.Foreground(tcell.ColorTeal).Bold(true)
	good   = normal.Foreground(tcell.ColorGreen).Bold(true)
	warn   = normal.Foreground(tcell.ColorOlive).Bold(true)
	danger = normal.Foreground(tcell.ColorMaroon).Bold(true)
	muted  = normal.Dim(true)
)

type line struct {
	text  string
	style tcell.Style
}

type page struct {
	title                         string
	header                        []line
	rows                          []line
	cursor                        int
	confirm                       bool
	readOnly                      bool
	home                          bool
	storage                       bool
	searchable, searching, review bool
	query, hint, footer           string
	toggle                        func(int)
	group                         func()
	updates                       <-chan func(*page)
	follow                        bool
}

func Run(ctx context.Context, version string, color bool) error {
	s, err := tcell.NewScreen()
	if err != nil {
		return err
	}
	if err = s.Init(); err != nil {
		return err
	}
	defer s.Fini()
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	events := make(chan tcell.Event)
	done := make(chan struct{})
	defer close(done)
	go s.ChannelEvents(events, done)
	t := terminal{s, events, ctx, version, !color}
	err = t.home()
	if errors.Is(err, quit) {
		return nil
	}
	return err
}

func (t *terminal) draw(x, y int, text string, style tcell.Style) {
	width, _ := t.screen.Size()
	if t.mono {
		style = style.Foreground(tcell.ColorDefault)
	}
	for _, r := range text {
		if !unicode.IsPrint(r) {
			r = ' '
		}
		w := runewidth.RuneWidth(r)
		if w == 0 {
			continue
		}
		if x+w > width-1 {
			break
		}
		t.screen.SetContent(x, y, r, nil, style)
		x += w
	}
}

func wrapLines(lines []line, width int) []line {
	var result []line
	for _, l := range lines {
		for _, part := range strings.Split(runewidth.Wrap(l.text, width), "\n") {
			result = append(result, line{part, l.style})
		}
	}
	return result
}

func (t *terminal) render(p *page) {
	t.screen.Clear()
	w, h := t.screen.Size()
	defer t.screen.Show()
	if w < 32 || h < 9 {
		t.draw(0, 0, "Resize to 32×9 or larger", warn)
		return
	}
	x := max(2, (w-84)/2)
	t.draw(x, 1, "Devsentry", accent)
	t.draw(x+12, 1, "/  "+runewidth.Truncate(p.title, max(1, w-2*x-17-len(t.version)), "…"), normal.Bold(true))
	if w >= 60 {
		t.draw(w-x-len(t.version), 1, t.version, muted)
	}
	t.draw(x, 2, strings.Repeat("─", w-2*x), muted)
	y := 4
	header := p.header
	if p.confirm && len(header) > 0 {
		header = wrapLines(p.header, w-2*x)
		if h < len(header)+10 {
			t.draw(x, y, "Resize to review removal", warn)
			t.draw(x, y+1, "Esc Cancel", muted)
			return
		}
	}
	if len(header) > 0 && h >= len(header)+10 {
		for _, l := range header {
			t.draw(x, y, l.text, l.style)
			y++
		}
		y++
	}
	// Wrap output at the current terminal width, including after a resize.
	rows := p.rows
	if p.readOnly {
		rows = wrapLines(p.rows, w-2*x-2)
	}
	n := max(1, h-y-3)
	first := max(0, min(p.cursor-n+1, len(rows)-n))
	if p.readOnly {
		if p.follow {
			p.cursor = len(rows)
		}
		p.cursor = min(p.cursor, max(0, len(rows)-n))
		first = p.cursor
	}
	for i := first; i < min(len(rows), first+n); i++ {
		l := rows[i]
		if i == p.cursor && !p.readOnly {
			l.style = accent
			if p.confirm && i == 1 {
				l.style = danger
			}
			t.draw(x, y, "❯", l.style)
			l.style = l.style.Reverse(true)
		}
		t.draw(x+2, y, l.text, l.style)
		y++
	}
	hint := "↑↓ Move   Enter Select   Esc Back   q Quit"
	if p.readOnly {
		hint = "↑↓ Scroll   Esc Back   q Quit"
	}
	if p.home {
		hint = "↑↓ Move   Enter Select   r Refresh   q Quit"
	}
	if w < 50 {
		hint = "↑↓  Enter  Esc  q"
	}
	if p.hint != "" {
		hint = p.hint
	}
	if p.storage && w < 72 {
		hint = "Space Mark  Enter Review  / Find"
		if w < 40 {
			hint = "Space  Enter  /  g  r  Esc"
		}
	}
	if p.review {
		hint = "↑↓ Scroll   Enter Continue   Esc Cancel"
	}
	if p.searching {
		hint = "Search /" + p.query + "▏"
	} else if p.query != "" {
		hint = "/" + p.query + "   Esc Clear   " + hint
	}
	if p.footer != "" {
		t.draw(x, h-3, p.footer, accent)
	}
	if p.confirm && runewidth.StringWidth(p.rows[1].text) > w-x-3 {
		hint = "Widen window to confirm"
	}
	t.draw(x, h-2, hint, muted)
	if len(rows) > n && w >= 60 && runewidth.StringWidth(hint) < w-2*x-10 {
		label := fmt.Sprintf("%d / %d", p.cursor+1, len(rows))
		t.draw(w-x-len(label), h-2, label, muted)
	}
}

func (t *terminal) choose(p *page) (int, error) {
	for {
		view := *p
		var indexes []int
		if p.query != "" {
			view.rows = nil
			for i, row := range p.rows {
				if strings.Contains(strings.ToLower(row.text), strings.ToLower(p.query)) {
					indexes = append(indexes, i)
					view.rows = append(view.rows, row)
				}
			}
		}
		count := len(view.rows)
		if count == 0 {
			message := "No matches"
			if p.query == "" {
				message = "Nothing to show"
			}
			view.rows = []line{{message, muted}}
			view.readOnly = true
		}
		if !p.readOnly {
			view.cursor = min(view.cursor, max(0, count-1))
		}
		t.render(&view)
		p.cursor = view.cursor
		index := p.cursor
		if len(indexes) > 0 && !p.readOnly {
			index = indexes[p.cursor]
		}
		select {
		case <-t.ctx.Done():
			return 0, quit
		case update, ok := <-p.updates:
			if !ok {
				p.updates = nil
				continue
			}
			update(p)
			continue
		case ev := <-t.events:
			if ev == nil {
				return 0, quit
			}
			k, ok := ev.(*tcell.EventKey)
			if !ok {
				continue
			}
			w, h := t.screen.Size()
			if p.searching && k.Key() != tcell.KeyCtrlC {
				switch k.Key() {
				case tcell.KeyEscape:
					p.searching = false
					p.query = ""
				case tcell.KeyEnter:
					p.searching = false
				case tcell.KeyBackspace, tcell.KeyBackspace2:
					q := []rune(p.query)
					if len(q) > 0 {
						p.query = string(q[:len(q)-1])
					}
				case tcell.KeyRune:
					if unicode.IsPrint(k.Rune()) && len(p.query) < 128 {
						p.query += string(k.Rune())
					}
				}
				p.cursor = 0
				continue
			}
			switch {
			case k.Key() == tcell.KeyEscape && p.query != "":
				p.query = ""
				p.cursor = 0
			case k.Rune() == '/' && p.searchable:
				p.searching = true
			case k.Rune() == ' ' && p.toggle != nil && count > 0:
				p.toggle(index)
			case k.Rune() == 'g' && p.group != nil:
				p.group()
				p.cursor = 0
			case k.Key() == tcell.KeyEnd && p.readOnly:
				p.follow = true
			case k.Key() == tcell.KeyCtrlC || k.Rune() == 'q':
				return 0, quit
			case k.Key() == tcell.KeyEscape || k.Key() == tcell.KeyBackspace2:
				return 0, back
			case w < 32 || h < 9:
				continue
			case k.Key() == tcell.KeyUp || k.Rune() == 'k':
				p.follow = false
				p.cursor = max(0, p.cursor-1)
			case k.Key() == tcell.KeyDown || k.Rune() == 'j':
				p.cursor++
				if !p.readOnly {
					p.cursor = min(p.cursor, len(p.rows)-1)
				}
			case k.Key() == tcell.KeyPgDn:
				p.cursor += max(1, h-7)
				if !p.readOnly {
					p.cursor = min(p.cursor, len(p.rows)-1)
				}
			case k.Key() == tcell.KeyPgUp:
				p.follow = false
				p.cursor = max(0, p.cursor-max(1, h-7))
			case k.Rune() == 'r' && (p.home || p.storage):
				return -1, nil
			case k.Key() == tcell.KeyEnter:
				if p.review {
					return 0, nil
				}
				if count == 0 && p.searchable {
					continue
				}
				if count == 0 || p.readOnly || (p.confirm && p.cursor == 0) {
					return 0, back
				}
				// Never approve an action whose target is clipped.
				if p.confirm {
					x := max(2, (w-84)/2)
					if runewidth.StringWidth(p.rows[1].text) > w-x-3 || (len(p.header) > 0 && h < len(wrapLines(p.header, w-2*x))+10) {
						continue
					}
				}
				return index, nil
			}
		}
	}
}

func (t *terminal) confirm(action string) error {
	_, err := t.choose(&page{title: "Confirm", rows: []line{{"Cancel", normal}, {action, danger}}, confirm: true})
	return err
}

func (t *terminal) show(title string, rows []line) error {
	_, err := t.choose(&page{title: title, rows: rows, readOnly: true})
	return err
}

// Keep navigation responsive during slow or unavailable Docker calls.
func load[T any](t *terminal, title string, fn func(context.Context) (T, error)) (T, error) {
	var zero T
	ctx, cancel := context.WithCancel(t.ctx)
	defer cancel()
	type result struct {
		value T
		err   error
	}
	ch := make(chan result, 1)
	go func() { v, err := fn(ctx); ch <- result{v, err} }()
	start := time.Now()
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()
	for {
		elapsed := time.Since(start)
		frame := []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")[int(elapsed/(150*time.Millisecond))%10]
		t.render(&page{title: title, rows: []line{{fmt.Sprintf("%c  Working…  %.1fs", frame, elapsed.Seconds()), accent}}, readOnly: true, hint: "Esc Cancel   q Quit"})
		select {
		case <-ctx.Done():
			return zero, quit
		case <-tick.C:
			continue
		case r := <-ch:
			return r.value, r.err
		case ev := <-t.events:
			if ev == nil {
				return zero, quit
			}
			if k, ok := ev.(*tcell.EventKey); ok {
				if k.Rune() == 'q' || k.Key() == tcell.KeyCtrlC {
					return zero, quit
				}
				if k.Key() == tcell.KeyEscape {
					return zero, back
				}
			}
		}
	}
}

// Refresh only while the page is open. Apply changes on the event loop so
// background reads never race a selection or a screen redraw.
func (t *terminal) watch(p *page, interval time.Duration, read func(context.Context) func(*page)) (int, error) {
	ctx, cancel := context.WithCancel(t.ctx)
	defer cancel()
	ch := make(chan func(*page))
	p.updates = ch
	go func() {
		timer := time.NewTicker(interval)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
			update := read(ctx)
			select {
			case <-ctx.Done():
				return
			case ch <- update:
			}
		}
	}()
	return t.choose(p)
}
