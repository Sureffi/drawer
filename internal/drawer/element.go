// element.go — the hooks module's door: one fence's source in, its drawing
// out as data, for a ui.render hook to hand Claude Code as its own
// elements.
//
// ui.render is asked about every fence and every assistant text block, on
// every screen a reply is drawn on, and it answers with elements rather
// than text: an Image is a picture Claude Code places, scrolls and clips
// itself, and Text is glyphs in colour.
//
// So this door hands back one fence's drawing, as data, one JSON object on
// stdout. The fence is a graph's unless -tag names svg, the language the
// module read off its label:
//
//	{"kind":"image","png":"…","columns":40,"rows":9,"alt":"…"}
//	{"kind":"text","lines":[[{"t":"╭──","c":"#d77757","d":true}, …], …]}
//	{"kind":"none"}
//
// image is the picture. text is one
// of two things and nothing else: the box drawing behind the wall
// (wall.go), or, with "notice":true, a notice over the source, which a
// fence the reply never closed does not get: that one is a reply cut off,
// not a graph somebody got wrong. Behind the wall an svg is that notice,
// SVG having no box drawing. none is a fence that stays as it arrived. The picture travels as bytes, not as a file name: Claude Code
// draws a named file only where the terminal reads files on this machine,
// which a terminal across ssh does not, and bytes everywhere it draws a
// picture at all.
//
// In a background job forced to draw Images every answer carries
// "viewers":true: it is picked for the windows watching the job now
// (elementForm), which come and go while the module's worker runs, and the
// module asks again rather than keep it.
//
// The hooks module runs this binary as a child of claude itself — measured
// on 2.1.283, its parent's fd 0 and 1 are the session's tty — so the
// window and the cell size are read off it. The width is not: the module hands over the columns ui.render
// reports, which are the columns of the screen being drawn, and a fork's
// view is not always the size the main thread last saw. It hands over the
// fence's indent besides, and the drawing is as wide as
// that leaves: the body's width less the indent it stands in.
//
// The deadline is the process's own. A layout under way runs to its end
// whatever the context says (layout.Door), and a large graph's runs for
// tens of seconds; this door answers at the deadline instead, with the
// notice that says so over the source, and returns, and the process
// ending with the answer is what stops the layout.

package drawer

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image/png"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/sureffi/drawer/internal/notice"
	"github.com/sureffi/drawer/internal/term"
)

// element is what one fence becomes on a render hook's screen.
type element struct {
	Kind    string   `json:"kind"`              // image, text or none
	PNG     string   `json:"png,omitempty"`     // image: the picture, base64
	Columns int      `json:"columns,omitempty"` // image: its box, in cells
	Rows    int      `json:"rows,omitempty"`
	Alt     string   `json:"alt,omitempty"`     // image: what it says where it cannot be a picture
	Lines   [][]span `json:"lines,omitempty"`   // text: the rows, as runs of one style
	Notice  bool     `json:"notice,omitempty"`  // text: the rows say why there is no drawing, over the source
	Viewers bool     `json:"viewers,omitempty"` // picked for whoever watches the job now: asked for again, not kept
}

// span is a run of one style in a row of text. The first three are what
// the wall's wire writes; the rest are the -list door's, read out of an
// item's inline markdown, and absent everywhere else.
type span struct {
	Text   string `json:"t"`
	Color  string `json:"c,omitempty"` // #rrggbb or a Claude Code colour name; empty is the terminal's own
	Dim    bool   `json:"d,omitempty"`
	Bold   bool   `json:"b,omitempty"`
	Italic bool   `json:"i,omitempty"`
	Strike bool   `json:"s,omitempty"`
	Href   string `json:"href,omitempty"` // a link's address: the module draws the run as a Link
}

// Claude Code's own bounds on an Image, read from the 2.1.283 type
// declarations and the 2.1.293 binary: 1 to 255 cells on each axis, at
// most 2 MiB of picture, and 1 to 4096 pixels a side of it. pixel.Cut cuts
// under all three; an Image past any is refused, and with it the whole
// message's tree, so the element is held to them here as well.
const (
	imageMaxCells = 255
	imageMaxBytes = 2 << 20
	imageMaxSide  = 4096
)

// sourceMax bounds what the door reads. A fence is a few hundred bytes; a
// megabyte is a model that has lost the plot, and the layout's deadline
// is not the place to find that out.
const sourceMax = 1 << 20

// runElement is the whole of the -element door: the source on stdin, one
// element on stdout. cols is the screen's width in cells, as ui.render
// reports it; zero or less reads the window.
// indent is the columns the fence stands in; less than zero is none. tag
// is the fence's language: dot or svg.
func (r run) runElement(ctx context.Context, tag string, cols, indent int) int {
	b, err := io.ReadAll(io.LimitReader(os.Stdin, sourceMax))
	if err != nil || !utf8.Valid(b) {
		json.NewEncoder(os.Stdout).Encode(element{Kind: "none"})
		return 0
	}
	probed, _ := r.probe()
	if cols <= 0 {
		cols = probed
	}
	width := bodyWidth(cols) - max(indent, 0)
	if width <= 0 {
		width = 100
	}
	src := string(b)
	el := answerBy(ctx, func() element { return r.elementOf(ctx, tag, src, width) }, func() element { return outOfTime(src, width) })
	el.Viewers = r.at.bg && r.at.forced
	json.NewEncoder(os.Stdout).Encode(el)
	return 0
}

// answerBy is the drawing, or late's answer where the deadline comes
// first. The drawing goes on in the background where it is late, so the
// caller ends the process with the answer rather than starting another
// layout beside it: two graphviz instances at once are a fatal error
// (layout.Door).
func answerBy(ctx context.Context, draw, late func() element) element {
	done := make(chan element, 1)
	go func() { done <- draw() }()
	select {
	case el := <-done:
		return el
	case <-ctx.Done():
		select {
		case el := <-done:
			return el
		default:
			return late()
		}
	}
}

// outOfTime is the door's answer where the deadline overtakes the
// drawing: the notice that says so, over the source.
func outOfTime(src string, width int) element {
	return textOf(noticeOver(notice.Reason(context.DeadlineExceeded), src, width), true)
}

// elementOf draws one fence for a render hook, width columns wide, in the
// language its tag names: the picture where Claude Code will draw one,
// the glyphs where it will not — for an svg, which has none, the notice
// that says so — and a notice over the source where the picture fails.
func (r run) elementOf(ctx context.Context, tag, src string, width int) element {
	if r.elementForm() == formGlyphs {
		if tag != "dot" {
			return textOf(noticeOver(noGlyphs, src, width), true)
		}
		return textOf(glyphRows(ctx, src, width))
	}
	el, err := r.image(ctx, tag, src, min(width, imageMaxCells))
	if err == nil {
		return el
	}
	return textOf(noticeOver(notice.Reason(err), src, width), true)
}

// textOf is rows as a text element, or none where there are no rows: not
// even a notice fits.
func textOf(rows []string, isNotice bool) element {
	if rows == nil {
		return element{Kind: "none"}
	}
	return element{Kind: "text", Lines: spansOf(rows), Notice: isNotice}
}

// elementForm is what a fence becomes here: an Image, or the glyphs. An Image Claude Code will
// not draw is its alt, one dim line, and the graph is gone — so this is
// Claude Code's own rule, read from the 2.1.283 binary, less one door:
//
//	tmux, screen or mosh                     glyphs, forced or not
//	a background job:
//	  not forced                             glyphs
//	  a viewer behind tmux, screen or mosh   glyphs
//	anything else                            picture
//
// Claude Code draws an Image always where CLAUDE_CODE_FORCE_TERMINAL_IMAGES
// is set, and never in a background job, under tmux or under screen
// otherwise. Forced under tmux it writes the escape bare, and tmux passes
// none: measured 2026-10-08, CC 2.1.293, tmux 3.7c, a blank box, and the
// escape's bytes in tmux's status line. A job's worker cannot see the tmux
// its viewer is in (term.Watching), and an Image it writes reaches that
// viewer the same way. settings.json's env is how the variable reaches a
// background job (measured, 2.1.293), and from there it reaches every
// other session too, so a forced tmux is the ordinary case and not a
// reader's choice; the module draws glyphs there. mosh drops the escape
// whoever writes it (term.Mosh).
//
// Elsewhere Claude Code also asks the terminal a graphics query, whose
// answer no hook is handed. drawer is for kitty and ghostty, which both
// answer it, so nothing stands in for it. A cell size the terminal did not
// name is cut for pixel.AssumedCell: the Image is fitted into its box
// either way.
func elementForm(at place) form {
	switch {
	case at.tmux, at.screen, at.mosh:
		return formGlyphs
	case at.bg && (!at.forced || at.watch == term.ViewBehind):
		return formGlyphs
	}
	return formPicture
}

func (r run) elementForm() form {
	return elementForm(r.at)
}

// image is the picture as an element: the cut
// handed back as bytes for Claude Code to send.
func (r run) image(ctx context.Context, tag, src string, width int) (element, error) {
	b, p, err := r.cut(ctx, tag, src, width)
	if err != nil {
		return element{}, err
	}
	if len(b) > imageMaxBytes || p.Cols < 1 || p.Rows < 1 || p.Cols > imageMaxCells || p.Rows > imageMaxCells {
		return element{}, errPastImage
	}
	if cfg, err := png.DecodeConfig(bytes.NewReader(b)); err != nil ||
		cfg.Width < 1 || cfg.Height < 1 || cfg.Width > imageMaxSide || cfg.Height > imageMaxSide {
		return element{}, errPastImage
	}
	return element{
		Kind:    "image",
		PNG:     base64.StdEncoding.EncodeToString(b),
		Columns: p.Cols,
		Rows:    p.Rows,
		Alt:     altOf(src),
	}, nil
}

// errPastImage is a cut outside Claude Code's bounds on an Image. pixel.Cut
// cuts under every one of them, so this is a cut that broke its own law.
var errPastImage = errors.New("the picture is past what Claude Code takes as an Image")

// altOf is what a picture says where it cannot be one, and to a screen
// reader: the source, on one line, cut where a line stops being read, with
// no control character in it.
func altOf(src string) string {
	words := strings.Fields(src)
	kept := words[:0]
	for _, w := range words {
		if w = printing(w); w != "" {
			kept = append(kept, w)
		}
	}
	s := strings.Join(kept, " ")
	if s == "" {
		return "graph"
	}
	const most = 200
	if utf8.RuneCountInString(s) <= most {
		return s
	}
	return string([]rune(s)[:most-1]) + "…"
}

// spansOf reads rows of glyphs back into runs of one style. The rows are
// box drawing's or a notice's, and the box drawing's wire writes four
// escapes and no others —
// SGR 39 and 38;2;r;g;b for the pen, 2 and 22 for the dim that structure
// nobody coloured is drawn in — so those four are read here, a reset
// besides, and anything else is passed over rather than printed. A
// control character a label or a notice's quoted source carries is
// dropped from the run: Claude Code refuses a whole tree whose Text holds
// one.
func spansOf(rows []string) [][]span {
	out := make([][]span, 0, len(rows))
	var cur span
	for _, row := range rows {
		line := []span{} // a row with no glyphs is [], never null: the module maps every row
		var b strings.Builder
		flush := func() {
			if t := printing(b.String()); t != "" {
				line = append(line, span{Text: t, Color: cur.Color, Dim: cur.Dim})
			}
			b.Reset()
		}
		for i := 0; i < len(row); i++ {
			if row[i] != 0x1b || i+1 >= len(row) || row[i+1] != '[' {
				b.WriteByte(row[i])
				continue
			}
			j := i + 2
			for j < len(row) && (row[j] < 0x40 || row[j] > 0x7e) {
				j++
			}
			if j < len(row) && row[j] == 'm' {
				flush()
				cur = sgr(cur, row[i+2:j])
			}
			i = j
		}
		flush()
		out = append(out, foldAir(line))
	}
	return out
}

// printing is s without its control characters: C0 but the tab, DEL and
// C1. They are dropped rather than shown as U+FFFD because the box drawing
// lays each one as a zero-width mark on the glyph before it, so a row
// without them is still as wide as its box.
func printing(s string) string {
	return strings.Map(func(r rune) rune {
		if (r < 0x20 && r != '\t') || (r >= 0x7f && r < 0xa0) {
			return -1
		}
		return r
	}, s)
}

// foldAir joins runs of one style, and gives a run of spaces to its
// neighbour whatever its style: a space shows no pen and no dim, and a
// run for one is an element spent on nothing.
func foldAir(line []span) []span {
	out := line[:0]
	for i, s := range line {
		if strings.Trim(s.Text, " ") == "" {
			if n := len(out); n > 0 {
				out[n-1].Text += s.Text
				continue
			}
			if i+1 < len(line) {
				line[i+1].Text = s.Text + line[i+1].Text
				continue
			}
		}
		if n := len(out); n > 0 && out[n-1].Color == s.Color && out[n-1].Dim == s.Dim {
			out[n-1].Text += s.Text
			continue
		}
		out = append(out, s)
	}
	return out
}

// sgr is the style one SGR sequence leaves a run in.
func sgr(s span, params string) span {
	f := strings.Split(params, ";")
	for i := 0; i < len(f); i++ {
		switch f[i] {
		case "", "0":
			s.Color, s.Dim = "", false
		case "2":
			s.Dim = true
		case "22":
			s.Dim = false
		case "39":
			s.Color = ""
		case "38":
			if i+4 < len(f) && f[i+1] == "2" {
				s.Color = hexOf(f[i+2], f[i+3], f[i+4])
				i += 4
			} else {
				return s // a pen this wire never writes: leave the run as it was
			}
		}
	}
	return s
}

// hexOf writes three decimal channels as #rrggbb.
func hexOf(r, g, b string) string {
	var sb strings.Builder
	sb.WriteByte('#')
	for _, c := range []string{r, g, b} {
		v, err := strconv.Atoi(c)
		if err != nil || v < 0 || v > 255 {
			v = 0
		}
		sb.WriteString(strconv.FormatInt(int64(0x100+v), 16)[1:])
	}
	return sb.String()
}
