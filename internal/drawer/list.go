// list.go — the -list door: one list block on stdin, its rows on stdout,
// laid out and styled by one hand.
//
// The hooks module cuts a reply's prose at its lists and hands each block
// here with the screen's width; back goes the -element door's text shape,
// rows of spans. Each level steps in two columns, and its items wrap to
// the width with the text hanging past the marker. A bullet is drawn as
// a bold square in the theme's marker ink, a number as itself, bold; a
// row of air stands between top-level items the source ran together.
// Inline markdown is read into the spans' own styles: bold, italic,
// strikethrough, code in the theme's code ink, a link as its text with
// its address on the span, which the module draws as a Link, clickable
// where the terminal clicks. Anything else is literal. A fence inside an
// item is its lines as they stand, dim, cut at the width rather than
// wrapped.
//
// A link's address rides the span only where it is one Claude Code's
// validator takes — https, or http on localhost — because a Link with any
// other href costs the whole tree, and with it the reply's drawing. Any
// other address stays in the text, said after the link's words.
//
// The door has no graphviz under it and answers at once; the deadline
// machinery of the -element door has nothing to bound here.

package drawer

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/sureffi/drawer/internal/grid"
	"github.com/sureffi/drawer/internal/theme"
)

// rail is a level's step: two columns of air, the same step Claude Code's
// own lists indent by. The hairline is gone; the marker carries the level.
const rail = "  "

// bullet is what a -, * or + marker is drawn as: a small square, bold,
// in the marker ink. A numbered marker keeps its number, bold.
const bullet = "▪"

// listMarker is a list item's opening: indent, a bullet or a number, and
// a space — the module's markerRe, character for character.
var listMarker = regexp.MustCompile(`^( *)([-*+]|\d{1,9}[.)])( |$)`)

// listFence is a fence line, as internal/fence reads one: the module
// keeps a fence inside the item it is indented into, and its lines come
// through here literal.
var listFence = regexp.MustCompile("^[ \t]*(`{3,}|~{3,})")

// inks is the list's paint, resolved by Main from the theme in force:
// the hairline, the marker, and an inline code span. An empty marker is
// the terminal's own text.
type inks struct {
	rail, marker, code string
}

// listInks is the list's paint from a theme file, or Claude Code's own
// where there is none: the subtle hairline, the terminal's text for the
// marker, the suggestion colour for code.
func listInks(th *theme.Theme) inks {
	ink := inks{rail: theme.Subtle(), code: "suggestion"}
	if th != nil {
		if c := th.Rail(); c != "" {
			ink.rail = c
		}
		ink.marker = th.Marker()
		if c := th.Code(); c != "" {
			ink.code = c
		}
	}
	return ink
}

// runList is the whole of the -list door. cols and indent are the
// -element door's: the screen's width as ui.render reports it, and the
// columns the block stands in.
func runList(_ context.Context, cols, indent int, pen inks) int {
	b, err := io.ReadAll(io.LimitReader(os.Stdin, sourceMax))
	if err != nil || !utf8.Valid(b) {
		json.NewEncoder(os.Stdout).Encode(element{Kind: "none"})
		return 0
	}
	width := bodyWidth(cols) - max(indent, 0)
	if width <= 8 {
		width = 100
	}
	rows := listLevel(strings.Split(strings.TrimRight(string(b), "\n"), "\n"), nil, width, pen)
	if len(rows) == 0 {
		json.NewEncoder(os.Stdout).Encode(element{Kind: "none"})
		return 0
	}
	json.NewEncoder(os.Stdout).Encode(element{Kind: "text", Lines: rows})
	return 0
}

// listLevel lays one level out: its items wrapped behind this level's
// rail — the hairline in pen — each deeper level recursing with the
// rails of its ancestors in front. ahead is those rails, drawn at the
// start of every row.
func listLevel(lines []string, ahead []span, width int, pen inks) [][]span {
	base := -1
	for _, l := range lines {
		if m := listMarker.FindStringSubmatch(l); m != nil {
			base = len(m[1])
			break
		}
	}
	if base < 0 {
		return nil
	}
	prefix := append(append([]span{}, ahead...), span{Text: rail, Color: pen.rail})
	room := width - 2*len(prefix)
	if room < 8 {
		room = 8
	}
	var rows [][]span
	blank := 0 // blank lines seen since the last drawn row
	flushBlank := func() {
		for ; blank > 0; blank-- {
			rows = append(rows, append([]span{}, prefix...))
		}
	}
	for i := 0; i < len(lines); {
		l := lines[i]
		if strings.TrimSpace(l) == "" {
			if len(rows) > 0 {
				blank++
			}
			i++
			continue
		}
		if f := listFence.FindStringSubmatch(l); f != nil {
			flushBlank()
			j := i
			for ; j < len(lines); j++ {
				rows = append(rows, literalRow(prefix, dedentBy(lines[j], base), room))
				if j > i && closesFence(f[1], lines[j]) {
					j++
					break
				}
			}
			i = j
			continue
		}
		m := listMarker.FindStringSubmatch(l)
		if m != nil && len(m[1]) >= base+2 {
			j := i + 1
			for j < len(lines) {
				n := lines[j]
				if strings.TrimSpace(n) == "" {
					j++
					continue
				}
				if d := listMarker.FindStringSubmatch(n); d != nil && len(d[1]) < base+2 {
					break
				} else if d == nil && leading(n) < base+2 {
					break
				}
				j++
			}
			flushBlank()
			rows = append(rows, listLevel(lines[i:j], prefix, width, pen)...)
			i = j
			continue
		}
		// an item: its marker line and the plain continuations under it.
		// A line with no marker is a paragraph of the item above, drawn
		// in the rail with no marker of its own.
		marker, text := "", strings.TrimLeft(l, " ")
		if m != nil {
			marker, text = m[2]+" ", l[len(m[0]):]
			if strings.ContainsAny(m[2], "-*+") {
				marker = bullet + " "
			}
		}
		para := []string{text}
		j := i + 1
		for j < len(lines) {
			n := lines[j]
			if strings.TrimSpace(n) == "" || listFence.MatchString(n) || listMarker.MatchString(n) {
				break
			}
			para = append(para, strings.TrimLeft(n, " "))
			j++
		}
		air := blank == 0 && marker != "" && len(rows) > 0 && len(ahead) == 0
		flushBlank()
		if air { // a row of air between top-level items the source ran together
			rows = append(rows, append([]span{}, prefix...))
		}
		first := append([]span{}, prefix...)
		rest := append([]span{}, prefix...)
		if marker != "" {
			first = append(first, span{Text: marker, Color: pen.marker, Bold: true})
			rest = append(rest, span{Text: strings.Repeat(" ", grid.Cells(marker))})
		}
		rows = append(rows, wrapSpans(inline(strings.Join(para, " "), pen.code), room-grid.Cells(marker), first, rest)...)
		i = j
	}
	return rows
}

// literalRow is one line as it stands — a fence's — dim, cut at the room.
func literalRow(prefix []span, text string, room int) []span {
	t := printing(text)
	if grid.Cells(t) > room {
		t = cutCells(t, room)
	}
	row := append([]span{}, prefix...)
	if t != "" {
		row = append(row, span{Text: t, Dim: true})
	}
	return row
}

// leading is the line's indent in spaces, the module's leadingSpaces.
func leading(s string) int {
	return len(s) - len(strings.TrimLeft(s, " "))
}

// dedentBy takes up to n spaces off the front.
func dedentBy(s string, n int) string {
	for i := 0; i < n && strings.HasPrefix(s, " "); i++ {
		s = s[1:]
	}
	return s
}

// closesFence says a line closes the run that opened a fence.
func closesFence(run, line string) bool {
	t := strings.TrimSpace(line)
	if len(t) < len(run) {
		return false
	}
	return strings.Trim(t, string(run[0])) == ""
}

// cutCells cuts s to at most n columns.
func cutCells(s string, n int) string {
	var b strings.Builder
	w := 0
	for _, r := range s {
		c := grid.Cells(string(r))
		if w+c > n {
			break
		}
		b.WriteRune(r)
		w += c
	}
	return b.String()
}

// ---- inline markdown ----

// inline reads an item's text into styled runs: **bold**, *italic* (and
// their underscore forms), `code` in the suggestion colour, ~~struck~~,
// and [text](address). One level, first match; markup that does not close
// is literal.
func inline(text string, code string) []span {
	var out []span
	plain := func(s string) {
		if s != "" {
			out = append(out, span{Text: s})
		}
	}
	for text != "" {
		i, m := nextMark(text)
		if m == nil {
			plain(text)
			break
		}
		plain(text[:i])
		text = text[i+len(m.open):]
		if m.link {
			t, href, rest, ok := readLink(text)
			text = rest
			if !ok {
				plain("[")
				continue
			}
			if safeHref(href) {
				out = append(out, span{Text: t, Href: href})
			} else {
				plain(t + " (" + href + ")")
			}
			continue
		}
		end := strings.Index(text, m.close)
		if end < 0 || end == 0 {
			plain(m.open)
			continue
		}
		run := m.style(text[:end])
		if run.Color == "suggestion" {
			run.Color = code
		}
		out = append(out, run)
		text = text[end+len(m.close):]
	}
	return out
}

// mark is one inline form: what opens it, what closes it, and the style
// its run carries.
type mark struct {
	open, close string
	link        bool
	style       func(string) span
}

var marks = []mark{
	{open: "**", close: "**", style: func(t string) span { return span{Text: t, Bold: true} }},
	{open: "__", close: "__", style: func(t string) span { return span{Text: t, Bold: true} }},
	{open: "~~", close: "~~", style: func(t string) span { return span{Text: t, Strike: true} }},
	{open: "`", close: "`", style: func(t string) span { return span{Text: t, Color: "suggestion"} }},
	{open: "*", close: "*", style: func(t string) span { return span{Text: t, Italic: true} }},
	{open: "_", close: "_", style: func(t string) span { return span{Text: t, Italic: true} }},
	{open: "[", link: true},
}

// nextMark finds the first opening in the text, the longer forms before
// the characters they contain.
func nextMark(text string) (int, *mark) {
	at, found := -1, (*mark)(nil)
	for k := range marks {
		if i := strings.Index(text, marks[k].open); i >= 0 && (at < 0 || i < at) {
			at, found = i, &marks[k]
		}
	}
	return at, found
}

// readLink reads text](address) after an opening bracket. ok is a link
// shaped like one; anything else hands the text back for the bracket to
// be literal.
func readLink(text string) (label, href, rest string, ok bool) {
	end := strings.Index(text, "](")
	if end < 0 {
		return "", "", text, false
	}
	shut := strings.Index(text[end+2:], ")")
	if shut < 0 {
		return "", "", text, false
	}
	return text[:end], text[end+2 : end+2+shut], text[end+2+shut+1:], true
}

// safeHref is an address Claude Code's Link validator takes: https, or
// http on this machine. Anything else would cost the whole tree.
func safeHref(href string) bool {
	return strings.HasPrefix(href, "https://") || strings.HasPrefix(href, "http://localhost")
}

// ---- wrap ----

// wrapSpans wraps styled runs to the room, greedy at spaces, the first
// row behind first and every other behind rest. A word past the whole
// room is cut rather than carried.
func wrapSpans(spans []span, room int, first, rest []span) [][]span {
	if room < 4 {
		room = 4
	}
	var rows [][]span
	row := append([]span{}, first...)
	used := 0
	flush := func() {
		rows = append(rows, row)
		row = append([]span{}, rest...)
		used = 0
	}
	put := func(s span) {
		if n := len(row); n > 0 && sameStyle(row[n-1], s) {
			row[n-1].Text += s.Text
		} else {
			row = append(row, s)
		}
		used += grid.Cells(s.Text)
	}
	for _, s := range spans {
		for _, word := range splitKeep(s.Text) {
			w := grid.Cells(word)
			if used > 0 && used+w > room {
				if strings.TrimSpace(word) == "" {
					continue // the break eats the space
				}
				flush()
			}
			for w > room && used == 0 { // a word no row holds
				head := cutCells(word, room)
				put(styled(s, head))
				word = word[len(head):]
				w = grid.Cells(word)
				if w > 0 {
					flush()
				}
			}
			if word != "" {
				put(styled(s, word))
			}
		}
	}
	if used > 0 || len(rows) == 0 {
		rows = append(rows, row)
	}
	return rows
}

// splitKeep cuts text into words and the spaces between them, both kept.
func splitKeep(s string) []string {
	var out []string
	for s != "" {
		n := 0
		for n < len(s) && s[n] == ' ' {
			n++
		}
		if n > 0 {
			out = append(out, s[:n])
			s = s[n:]
			continue
		}
		if i := strings.IndexByte(s, ' '); i > 0 {
			out = append(out, s[:i])
			s = s[i:]
		} else {
			out = append(out, s)
			s = ""
		}
	}
	return out
}

// styled is s's style on other text.
func styled(s span, text string) span {
	c := s
	c.Text = printing(text)
	return c
}

// sameStyle says two runs may fold into one.
func sameStyle(a, b span) bool {
	return a.Color == b.Color && a.Dim == b.Dim && a.Bold == b.Bold &&
		a.Italic == b.Italic && a.Strike == b.Strike && a.Href == b.Href && a.Href == ""
}
