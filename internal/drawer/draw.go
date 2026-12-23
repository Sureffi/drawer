// draw.go — what a fence becomes, and the picture it is cut to.
//
// Where a picture reaches, a fence is one (cut). Where none does, a graph
// is box drawing (wall.go) and an svg a notice over its source. A picture
// that fails for a reason a picture cannot fix — a DOT syntax error, the
// deadline — is a notice over the source too, where the notice fits:
// notice.Draw wants 24 columns. Box drawing does not stand in for it.

package drawer

import (
	"context"
	"strings"

	"github.com/sureffi/drawer/internal/notice"
	"github.com/sureffi/drawer/internal/pixel"
)

// CC's own left margin for a message body.
const inset = 6

// bodyWidth is the room a message body has in a window that many columns
// wide. The window is the terminal's to describe; the margin is CC's.
func bodyWidth(cols int) int {
	if cols > inset {
		return cols - inset
	}
	return cols
}

// cut is the picture for a fence in its language: graphviz's for a
// graph, resvg's for an svg.
func (r run) cut(ctx context.Context, tag, src string, width int) ([]byte, pixel.Picture, error) {
	if tag == "dot" {
		return pixel.Cut(ctx, r.theme.get(ctx), src, width, r.geom)
	}
	return pixel.CutSVG(ctx, r.theme.get(ctx), src, width, r.geom)
}

// noticeOver is the notice that says why, with the source under it, or nil
// where not even a notice fits: a reader gets both the reason and the DOT
// it was about.
func noticeOver(reason, src string, width int) []string {
	box := notice.Draw(reason, width, 8)
	if box == nil {
		return nil
	}
	rows := append(box, "")
	return append(rows, strings.Split(strings.TrimSuffix(src, "\n"), "\n")...)
}

// noGlyphs is why an svg is its source behind the wall: there is no
// picture here, and SVG has no box drawing.
const noGlyphs = "no picture reaches this screen, and svg has no box drawing"

// sessionContext is what a model should know at the start of a session, for a
// SessionStart hook to hand it: that a ```dot fence in a reply is drawn in
// place — and where a picture reaches, an ```svg fence too — and what this
// place draws it as, which is what a graph should be written for. Without it
// a model that has never heard of drawer writes mermaid, or boxes out of
// hyphens, and neither is a picture. Where there is no screen, nothing draws
// it, and the line says the fence stays DOT.
func (r run) sessionContext() string {
	const write = "For any diagram, write graphviz DOT in a ```dot fence, not mermaid and not ASCII art."
	const shape = " Up to about a dozen nodes it draws as written; past that it goes top-down and tall."
	const only = " An ```svg fence has no box drawing and shows as source here."
	switch {
	case !r.at.tty:
		return "drawer: a ```dot fence in a reply stays as DOT here, for this session's output is not a terminal. " + write + "\n"
	case r.elementForm() == formGlyphs:
		return "drawer: a ```dot fence in a reply is drawn in place, in box-drawing glyphs, in the colours the graph asks for: " +
			"clusters, node shapes, records, multi-line labels, edge labels and dashed or heavy edges all draw; " +
			"HTML labels print their markup, and a filled node draws its outline, not a block of paint. " + write + shape + only + "\n"
	}
	return "drawer: ```dot and ```svg fences in a reply draw in place, as pictures. " +
		"A diagram is DOT in a ```dot fence, not mermaid, not ASCII art. " +
		"A screen, a mockup, a layout is SVG in an ```svg fence, in the reply, not a file, not an artifact. " +
		"Up to about a dozen nodes a graph draws as written; past that it goes top-down and tall.\n"
}
