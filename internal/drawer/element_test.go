// element_test.go — laws for the element door: the drawing a render hook
// is handed, and the form the place gives it.

package drawer

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/sureffi/drawer/internal/pixel"
	"github.com/sureffi/drawer/internal/term"
)

// Box drawing's wire writes four escapes and a render hook draws none:
// every one of them comes back as a style on a run, a run of air goes to
// its neighbour, and an escape the wire never writes is passed over rather
// than printed.
func TestSpansReadTheEscapesTheWireWrites(t *testing.T) {
	row := "\x1b[2m╭──\x1b[22m  \x1b[38;2;215;119;87mA\x1b[39m\x1b[5m b\x1b[0m\x1b[2m┤\x1b[22m"
	got := spansOf([]string{row, ""})
	want := [][]span{
		{
			{Text: "╭──  ", Dim: true},
			{Text: "A", Color: "#d77757"},
			{Text: " b"},
			{Text: "┤", Dim: true},
		},
		{},
	}
	g, _ := json.Marshal(got)
	w, _ := json.Marshal(want)
	if !bytes.Equal(g, w) {
		t.Fatalf("spans\n got %s\nwant %s", g, w)
	}
}

// A picture that fails is a notice over its source here too, and it says
// it is one: a reply cut off mid-fence gets its source back rather than a
// reason, and only the module can tell which rows those are. Behind the
// wall, a graph box drawing cannot hold is the same. Every row is an
// array, the empty one too: the module maps over every row it is handed,
// and a notice always carries the blank row between the reason and the
// source.
func TestAnElementNoticeSaysItIsOne(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, c := range []struct {
		name, src string
		at        place
	}{
		{"a typo, where a picture goes", "digraph {\n  alpha -> \n}", place{tty: true}},
		{"too wide for box drawing, behind the wall", "digraph { rankdir=LR; alpha -> \"a label far wider than thirty columns of window\" }", place{tty: true, tmux: true}},
	} {
		el := (run{at: c.at, theme: &inForce{}}).elementOf(t.Context(), "dot", c.src, 30)
		if el.Kind != "text" || !el.Notice {
			t.Fatalf("%s: came back as %q (notice %v)", c.name, el.Kind, el.Notice)
		}
		var all strings.Builder
		for _, line := range el.Lines {
			for _, s := range line {
				all.WriteString(s.Text)
			}
			all.WriteByte('\n')
		}
		if !strings.Contains(all.String(), "no diagram") || !strings.Contains(all.String(), "alpha ->") {
			t.Fatalf("%s: notice without its source, or source without its notice:\n%s", c.name, all.String())
		}
		b, err := json.Marshal(el)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(b, []byte("null")) {
			t.Fatalf("%s: a notice's JSON carries a null: %s", c.name, b)
		}
	}
}

// A drawing the deadline overtakes is answered at the deadline: a layout
// under way does not stop for a context, so the door does not wait for
// it. The answer is late's, and the door's late is the notice that says
// the layout ran out of time, over the source.
func TestALateDrawingIsANotice(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	release := make(chan struct{})
	defer close(release)
	late := func() element { return element{Kind: "late"} }
	el := answerBy(ctx, func() element {
		<-release
		return element{Kind: "text"}
	}, late)
	if el.Kind != "late" {
		t.Errorf("a drawing past its deadline came back as %q", el.Kind)
	}
	if el := answerBy(t.Context(), func() element { return element{Kind: "text"} }, late); el.Kind != "text" {
		t.Errorf("a drawing inside its deadline came back as %q", el.Kind)
	}

	el = outOfTime("digraph { a -> b }", 80)
	var said strings.Builder
	for _, line := range el.Lines {
		for _, s := range line {
			said.WriteString(s.Text)
		}
		said.WriteString("\n")
	}
	if el.Kind != "text" || !el.Notice || !strings.Contains(said.String(), "the layout ran out of time") || !strings.HasSuffix(said.String(), "digraph { a -> b }\n") {
		t.Errorf("the door's answer at the deadline is not the notice over the source: %q, notice %v:\n%s", el.Kind, el.Notice, said.String())
	}
}

// elementThroughMain is the door through Main: src on stdin, args on the
// command line, the one element it prints.
func elementThroughMain(t *testing.T, src string, args ...string) element {
	t.Helper()
	in, err := os.CreateTemp(t.TempDir(), "stdin-*")
	if err != nil {
		t.Fatal(err)
	}
	in.WriteString(src)
	in.Seek(0, 0)
	was := os.Stdin
	os.Stdin = in
	defer func() { os.Stdin = was; in.Close() }()
	out := captured(t)
	if code := Main(args); code != 0 {
		t.Fatalf("exit %d", code)
	}
	var el element
	if err := json.Unmarshal([]byte(out()), &el); err != nil {
		t.Fatal(err)
	}
	return el
}

// outsideTmux stands a law that goes through Main outside every tmux,
// whatever the shell running the suite stands in: a run built under a
// live tmux asks that tmux which terminal is behind its pane.
func outsideTmux(t *testing.T) {
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_PANE", "")
}

// The element's form is Claude Code's rule for an Image, less the door a
// forced tmux opens: an Image it refuses is one dim line of alt, and one it
// writes bare into tmux is a blank box and bytes in tmux's status line.
// tmux, screen and mosh forced or not, a background job nobody forced, and
// a forced one with a viewer behind any of those are glyphs. Everything
// else is a picture, whatever the terminal is called and whether or not it
// named a cell size.
func TestTheElementFormIsClaudeCodesImageRule(t *testing.T) {
	for _, c := range []struct {
		name  string
		at    place
		draws form
	}{
		{"a window", place{tty: true}, formPicture},
		{"a window, forced", place{tty: true, forced: true}, formPicture},
		{"stdout not the terminal", place{}, formPicture},
		{"tmux", place{tty: true, tmux: true}, formGlyphs},
		{"tmux, forced", place{tty: true, tmux: true, forced: true}, formGlyphs},
		{"screen", place{tty: true, screen: true}, formGlyphs},
		{"screen, forced", place{tty: true, screen: true, forced: true}, formGlyphs},
		{"a background job", place{tty: true, bg: true}, formGlyphs},
		{"a background job, forced", place{tty: true, bg: true, forced: true}, formPicture},
		{"a background job in tmux, forced", place{tty: true, tmux: true, bg: true, forced: true}, formGlyphs},
		{"mosh", place{tty: true, mosh: true}, formGlyphs},
		{"mosh, forced", place{tty: true, mosh: true, forced: true}, formGlyphs},
		{"a forced job nobody watches", place{tty: true, bg: true, forced: true, watch: term.ViewNobody}, formPicture},
		{"a forced job watched from a window", place{tty: true, bg: true, forced: true, watch: term.ViewDirect}, formPicture},
		{"a forced job watched from behind tmux", place{tty: true, bg: true, forced: true, watch: term.ViewBehind}, formGlyphs},
		{"a job watched from a window", place{tty: true, bg: true, watch: term.ViewDirect}, formGlyphs},
	} {
		if got := elementForm(c.at); got != c.draws {
			t.Errorf("%s: draws %d, want %d", c.name, got, c.draws)
		}
	}
}

// A picture for Claude Code: a whole PNG within its two megabytes, a box
// inside its 255 cells each way, and an alt that is one line.
func TestAnImageElementIsOneClaudeCodeTakes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	r := run{geom: term.Geom{CellW: 10, CellH: 21}, theme: &inForce{}}
	src := "digraph {\n  rankdir=LR;\n  wire -> grid -> paint\n}"
	el := r.elementOf(t.Context(), "dot", src, 300)
	if el.Kind != "image" {
		t.Fatalf("a window with a cell size came back as %q", el.Kind)
	}
	png, err := base64.StdEncoding.DecodeString(el.PNG)
	if err != nil || !bytes.HasPrefix(png, []byte("\x89PNG\r\n\x1a\n")) || len(png) > imageMaxBytes {
		t.Fatalf("not a PNG Claude Code takes: %d bytes, %v", len(png), err)
	}
	if el.Columns < 1 || el.Columns > imageMaxCells || el.Rows < 1 || el.Rows > imageMaxCells {
		t.Errorf("a %d×%d box is outside Claude Code's 1 to 255", el.Columns, el.Rows)
	}
	if el.Alt != "digraph { rankdir=LR; wire -> grid -> paint }" {
		t.Errorf("alt is %q", el.Alt)
	}

	// A 61-node chain cut for the assumed cell by rows alone was 9x234
	// cells and 81x4666 px, an Image Claude Code refused, and with it the
	// whole message's tree (measured, claude plugin test, 2.1.293).
	var chain strings.Builder
	chain.WriteString("digraph { rankdir=TB; ")
	for i := 1; i < 61; i++ {
		chain.WriteString("n" + strconv.Itoa(i-1) + " -> n" + strconv.Itoa(i) + "; ")
	}
	chain.WriteString("}")
	el = (run{theme: &inForce{}}).elementOf(t.Context(), "dot", chain.String(), 94)
	if el.Kind != "image" {
		t.Fatalf("a 61-node chain came back as %q", el.Kind)
	}
	png, err = base64.StdEncoding.DecodeString(el.PNG)
	if err != nil {
		t.Fatal(err)
	}
	if w, h, err := pngSize(png); err != nil || w > imageMaxSide || h > imageMaxSide {
		t.Errorf("a 61-node chain is a %dx%d px picture (%v); Claude Code takes 1 to %d a side", w, h, err, imageMaxSide)
	}
}

// A terminal that names no cell size still gets a picture: it is cut for
// pixel.AssumedCell, and Claude Code fits it into its box whatever cell it
// was painted for. The same fence under tmux is glyphs, forced or not.
func TestAnElementNeedsNoCellSize(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	src := "digraph { a -> b }"
	el := (run{theme: &inForce{}}).elementOf(t.Context(), "dot", src, 80)
	if el.Kind != "image" {
		t.Fatalf("a window that named no cell size came back as %q", el.Kind)
	}
	png, err := base64.StdEncoding.DecodeString(el.PNG)
	if err != nil {
		t.Fatal(err)
	}
	w, _, err := pngSize(png)
	if err != nil {
		t.Fatal(err)
	}
	if w != el.Columns*pixel.AssumedCell.CellW {
		t.Errorf("the picture is %d px across %d columns; cut for the assumed cell it is %d", w, el.Columns, el.Columns*pixel.AssumedCell.CellW)
	}
	under := run{at: place{tty: true, tmux: true, forced: true}, theme: &inForce{}}
	if el := under.elementOf(t.Context(), "dot", src, 80); el.Kind != "text" {
		t.Errorf("a forced tmux came back as %q; Claude Code's Image there is a blank box", el.Kind)
	}
}

// The alt is read on one line, where a picture could not be one, and it
// stops where a line stops being read.
func TestTheAltIsOneLine(t *testing.T) {
	long := "digraph { " + strings.Repeat("a -> b;\n", 100) + "}"
	alt := altOf(long)
	if strings.ContainsAny(alt, "\n\t") || len([]rune(alt)) > 200 || !strings.HasSuffix(alt, "…") {
		t.Errorf("alt is not one cut line: %q", alt)
	}
	if altOf("  \n ") != "graph" {
		t.Errorf("an empty source has alt %q", altOf("  \n "))
	}
}

// A control character in a label or in a notice's quoted source reaches
// neither a run nor the alt: Claude Code refuses a whole tree whose Text
// holds one. What prints around it stays. The rows are the wall's, where
// a label is drawn as text.
func TestNoControlCharacterReachesAnElement(t *testing.T) {
	const controls = "\x00\x01\a\b\n\v\f\r\x1b\x1f\x7f\u0080\u0085\u009b\u009f"
	src := "digraph { a [label=\"x\ay\x1bq\x01r\x7fs\u009bt\"]; a -> \"a label far wider than thirty columns\" }"
	r := run{at: place{tty: true, mosh: true}, theme: &inForce{}}
	for _, c := range []struct {
		name   string
		width  int
		notice bool
	}{
		{"drawing", 80, false},
		{"notice", 30, true},
	} {
		el := r.elementOf(t.Context(), "dot", src, c.width)
		if el.Kind != "text" || el.Notice != c.notice {
			t.Fatalf("%s: came back as %q (notice %v)", c.name, el.Kind, el.Notice)
		}
		var all strings.Builder
		for _, line := range el.Lines {
			for _, s := range line {
				if strings.ContainsAny(s.Text, controls) {
					t.Errorf("%s: a run carries a control character: %q", c.name, s.Text)
				}
				all.WriteString(s.Text)
			}
		}
		if !strings.Contains(all.String(), "xyqrst") {
			t.Errorf("%s: the label lost what prints around its controls:\n%s", c.name, all.String())
		}
	}
	alt := altOf(src + "\n\a \x1b\u0085end")
	if strings.ContainsAny(alt, controls+"\t") || !strings.HasSuffix(alt, "xyqrst\"]; a -> \"a label far wider than thirty columns\" } end") {
		t.Errorf("alt is %q", alt)
	}
}

// In a background job forced to draw Images the answer is the viewers':
// an Image for windows it reaches and box drawing while one watches from
// behind tmux, screen or mosh, and they come and go for as long as the
// module's worker runs. The door says so, and the module asks again
// rather than keep it. Anywhere else the answer is the screen's, and kept.
func TestAForcedJobsElementIsMarkedTheViewers(t *testing.T) {
	outsideTmux(t)
	t.Setenv("HOME", t.TempDir())
	for _, c := range []struct {
		name    string
		at      place
		kind    string
		viewers bool
	}{
		{"a window", place{tty: true}, "image", false},
		{"a forced job nobody watches", place{tty: true, bg: true, forced: true, watch: term.ViewNobody}, "image", true},
		{"a forced job watched from behind tmux", place{tty: true, bg: true, forced: true, watch: term.ViewBehind}, "text", true},
		{"a job not forced", place{tty: true, bg: true}, "text", false},
	} {
		standAt(t, c.at)
		el := elementThroughMain(t, "digraph { a -> b }", "-element", "-cols", "80")
		if el.Kind != c.kind || el.Viewers != c.viewers {
			t.Errorf("%s: came back as %q, viewers %v; want %q, viewers %v", c.name, el.Kind, el.Viewers, c.kind, c.viewers)
		}
	}
}

// The door itself, through Main: the source on stdin, one JSON object on
// stdout, whatever the source is.
func TestTheElementDoorPrintsOneObject(t *testing.T) {
	outsideTmux(t)
	t.Setenv("TERM", "xterm-256color")
	for _, c := range []struct{ src, kind string }{
		{"digraph { a -> b }", "image"},
		{"\xff\xfe not text", "none"},
	} {
		in, err := os.CreateTemp(t.TempDir(), "stdin-*")
		if err != nil {
			t.Fatal(err)
		}
		in.WriteString(c.src)
		in.Seek(0, 0)
		was := os.Stdin
		os.Stdin = in
		out := captured(t)
		code := Main([]string{"-element", "-cols", "80"})
		os.Stdin = was
		in.Close()
		got := out()
		if code != 0 {
			t.Fatalf("%q: exit %d", c.src, code)
		}
		var el element
		if err := json.Unmarshal([]byte(got), &el); err != nil || strings.Count(strings.TrimSpace(got), "\n") != 0 {
			t.Fatalf("%q: not one JSON object: %q", c.src, got)
		}
		if el.Kind != c.kind {
			t.Errorf("%q came back as %q, want %q", c.src, el.Kind, c.kind)
		}
	}
}
