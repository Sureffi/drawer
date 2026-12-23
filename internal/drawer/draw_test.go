// draw_test.go — laws for what a fence becomes: which form the place
// gives it, and what stands in its place.

package drawer

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/sureffi/drawer/internal/pixel"
)

// TestMain stands every law in no place at all: claude's stdout not the
// terminal, no tmux, no screen, no job, nothing forced. go test runs under
// the go command, whose stdout is a terminal at home and a pipe on CI, and
// a law that read it would answer differently in each. A
// law that wants a place names it, with standAt or in a run literal.
func TestMain(m *testing.M) {
	readPlace = func() place { return place{} }
	os.Exit(m.Run())
}

// standAt stands the runs one law builds through newRun in the place it
// names.
func standAt(t *testing.T, at place) {
	t.Helper()
	was := readPlace
	readPlace = func() place { return at }
	t.Cleanup(func() { readPlace = was })
}

// pictureAt is a run that draws the picture: in a window, its theme derived
// from a home with no settings in it, and its cell the assumed one.
func pictureAt(t *testing.T) run {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	return run{at: place{tty: true}, geom: pixel.AssumedCell, theme: &inForce{}}
}

// textIn is an element's rows as a reader sees them, one a line.
func textIn(el element) string {
	var b strings.Builder
	for i, line := range el.Lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		for _, s := range line {
			b.WriteString(s.Text)
		}
	}
	return b.String()
}

// A picture that fails for a reason a picture cannot fix is a notice over
// the source and never box drawing: a source graphviz will not read, a
// deadline already spent. The rows are the notice, a blank, and the source,
// whole.
func TestAFailedPictureIsANoticeOverTheSource(t *testing.T) {
	spent, cancel := context.WithCancel(t.Context())
	cancel()
	for _, c := range []struct {
		name, src, why string
		ctx            context.Context
	}{
		{"a typo", "digraph {\n  a -> \n}", "graphviz could not read this", t.Context()},
		{"the deadline", "digraph { a -> b }", "ran out of time", spent},
	} {
		r := pictureAt(t)
		r.theme.get(t.Context()) // derived on a live clock: the theme is not what is spent
		el := r.elementOf(c.ctx, "dot", c.src, 60)
		said := textIn(el)
		if el.Kind != "text" || !el.Notice {
			t.Fatalf("%s: came back as %q (notice %v)", c.name, el.Kind, el.Notice)
		}
		if !strings.Contains(said, "no diagram") || !strings.Contains(strings.Join(strings.Fields(said), " "), c.why) {
			t.Errorf("%s: the notice does not say %q:\n%s", c.name, c.why, said)
		}
		if !strings.HasSuffix(said, "\n\n"+c.src) {
			t.Errorf("%s: the source is not under the notice, whole:\n%s", c.name, said)
		}
		if strings.ContainsAny(said, "▶◀▲▼") {
			t.Errorf("%s: a drawing came back with the notice:\n%s", c.name, said)
		}
	}
}

// Behind the wall the graph is box drawing, lines and arrowheads, in the
// colours it asked for, and where box drawing cannot hold it, a notice over
// the source.
func TestBehindTheWallTheGraphIsBoxDrawing(t *testing.T) {
	r := run{at: place{tty: true, mosh: true}, theme: &inForce{}}
	el := r.elementOf(t.Context(), "dot", "digraph { rankdir=LR; a -> b [color=\"#f7768e\"]; b -> c }", 90)
	if el.Kind != "text" || el.Notice || !strings.Contains(textIn(el), "▶") {
		t.Fatalf("mosh did not get box drawing:\n%s", textIn(el))
	}
	coloured := false
	for _, line := range el.Lines {
		for _, s := range line {
			coloured = coloured || s.Color == "#f7768e"
		}
	}
	if !coloured {
		t.Error("the edge the graph coloured lost its colour on the way")
	}
	el = r.elementOf(t.Context(), "dot", "digraph { rankdir=LR; alpha -> \"a label far wider than thirty columns of window\" }", 30)
	if !el.Notice || !strings.Contains(textIn(el), "alpha ->") {
		t.Fatalf("a graph box drawing cannot hold came back without its notice or its source:\n%s", textIn(el))
	}
}

// The line a session opens with names what will draw here: pictures and
// both languages in a window, box drawing and no svg behind the wall, and
// DOT left as DOT where there is no screen.
func TestTheContextLineSaysWhatWillDraw(t *testing.T) {
	for _, c := range []struct {
		name, want string
		at         place
	}{
		{"a window", "draw in place, as pictures", place{tty: true}},
		{"a forced job", "draw in place, as pictures", place{tty: true, bg: true, forced: true}},
		{"tmux", "svg fence has no box drawing", place{tty: true, tmux: true}},
		{"a job not forced", "in box-drawing glyphs", place{tty: true, bg: true}},
		{"a pipe", "stays as DOT here", place{}},
	} {
		if said := (run{at: c.at}).sessionContext(); !strings.Contains(said, c.want) || strings.Count(said, "\n") != 1 {
			t.Errorf("%s: want %q in one line, got %q", c.name, c.want, said)
		}
	}
}
