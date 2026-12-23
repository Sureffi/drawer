// pixel.go — the drawing, in real pixels.
//
// This is the drawing a graph gets wherever a picture reaches the screen.
// What can fail here fails with an error written to be read, and the
// caller puts it in a notice over the source: a deadline already spent, a
// source graphviz will not read, a block too narrow to be a picture of
// anything. A graph too big for its block is not one of those: it is drawn
// smaller, and a terminal that names no cell size gets a picture cut for
// an assumed one; cut.go says why both are still the whole picture.
//
// One thing has to be true, and it is about the terminal alone: it has to
// draw kitty's Unicode placeholders — kitty or ghostty — because those
// cells are the one way an image can live in cells and therefore scroll,
// wrap and copy exactly like text. Nothing asks the terminal's name for
// it: drawer is for those two. Measured on the rig 2026-09-06, wezterm,
// konsole and alacritty each printed 576 tofu boxes where a picture was.
//
// Nothing else is asked of the box. The wasm writes the layout as json,
// which is xdot — every polygon, bezier, ellipse and text anchor graphviz
// would have painted — and paint.go paints it, in this process, in type
// this binary carries.
//
// graphviz's own PNG backend is still not the answer, and the reason is
// not the dependency: measured, goccy/go-graphviz's renderer silently
// drops an edge stroke past hairline and loses them outright at dpi=192,
// fills a shape without stroking the outline xdot says to stroke, and sets
// type in Go Regular, which is proportional, while the layout was measured
// in Courier. What it shares with this file is the rasteriser underneath;
// what it does with the drawing is the part that had to be written here.

package pixel

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/goccy/go-graphviz"
	"github.com/goccy/go-graphviz/cgraph"
	"github.com/sureffi/drawer/internal/layout"
	"github.com/sureffi/drawer/internal/theme"
)

// ---------- the drawing, themed ----------

// The theme goes on through cgraph, on the parsed graph, and only where the
// model left an attribute unset: a node it painted keeps its paint, and
// around that paint graphviz's own defaults apply — `fillcolor=pink` gets
// black text, as `dot` would give it. A shape it asked for is the shape it
// gets, records and diamonds included. Nothing is spliced into the source
// text: that text is the model's, it arrives split at boundaries nobody
// chose, and it is the readable fallback — a theme that edits it can damage
// the one thing that always has to keep working.
//
// What the theme says is in internal/theme; Claude Code's stands the picture
// on the terminal's own ground. Measured on a translucent kitty over a
// wallpaper: an opaque slab was the one thing in the picture that said
// "pasted in", and it was the first thing a reader saw.

// Type is measured in Courier, always. The wasm has no font system:
// graphviz measures a label from tables built into it, and the tables know
// Courier's advance exactly — 0.6em, which is every terminal monospace's
// advance too. Any other name, "monospace" included, falls back to Times
// metrics and the labels run out of their boxes; measured, "API Server 1"
// overran its box by two glyphs. So fontname is the one attribute always
// written, over the model and over the theme alike: a label measured in one
// face and set in another is that overrun again. What the picture is
// finally set in is paint.go's answer, and Go Mono's advance is 0.602em
// against Courier's 0.600.
const (
	pxLayoutFont = "Courier"
	pxAdvance    = 0.6 // em per glyph: Courier's, and every terminal's
)

// FontPt is the type size that puts one glyph in one cell. The picture is
// cut to whole columns at a zoom of one, so a label set at this size is the
// terminal's own text size and a node reads as text that grew a border.
// Zero when the cell is unknown, and graphviz keeps its 14pt.
func FontPt(cellW int) float64 {
	if cellW <= 0 {
		return 0
	}
	return float64(cellW) / pxAdvance / pxPerPt
}

// RenderThemed lays the source out in a theme and reads back what graphviz
// would have drawn.
//
// Node sizes are graphviz's own here, unlike the cell renderer's, which
// forces every box to its label's width in cells. There the cells do the
// typography and graphviz only places boxes; here graphviz is drawing the
// picture, so it gets to measure its own type.
//
// force overrides the orientation the source asked for; empty leaves the
// author's choice alone.
func RenderThemed(ctx context.Context, th *theme.Theme, src string, fontPt float64, force cgraph.RankDir) (*layout.Drawing, error) {
	var d *layout.Drawing
	err := layout.Door(ctx, src, func(ctx context.Context, g *graphviz.Graphviz, graph *cgraph.Graph) error {
		if force != "" {
			graph.SetRankDir(force)
		}
		inlineEdgeLabels(graph, th, fontPt, isDigraph(src))

		type getter = func(string) string
		type setter = func(string, string, string) error
		// unset writes an attribute only where the source left it empty. An
		// attribute the source declared at `node [...]` reads as set on every
		// node, which is what the model meant by declaring it there.
		unset := func(get getter, set setter, key, val string) {
			if val != "" && get(key) == "" {
				set(key, val, "")
			}
		}
		// apply is a theme's declarations, less the ones that are rules.
		apply := func(get getter, set setter, decl map[string]string, rules ...string) {
			for k, v := range decl {
				if !slices.Contains(rules, k) {
					unset(get, set, k, v)
				}
			}
		}
		size := ""
		if fontPt > 0 {
			size = strconv.FormatFloat(fontPt, 'f', 2, 64)
		}
		// typeset is the two type rules: always Courier, and the theme's size
		// where it has one, else the cell's.
		typeset := func(get getter, set setter, decl map[string]string) {
			set("fontname", pxLayoutFont, "")
			if fs := decl["fontsize"]; fs != "" {
				unset(get, set, "fontsize", fs)
			} else {
				unset(get, set, "fontsize", size)
			}
		}
		for n, _ := graph.FirstNode(); n != nil; n, _ = graph.NextNode(n) {
			apply(n.GetStr, n.SafeSet, th.Node, "fillcolor", "style", "fontcolor", "fontname", "fontsize")
			// The fill rule. A node the model filled, or styled filled, is the
			// model's: its fill, its style and its text colour stay as graphviz
			// would give them. Any other node takes the theme's fill, with
			// "filled" added to whichever style it has, and the theme's text.
			style := n.GetStr("style")
			modelFilled := n.GetStr("fillcolor") != "" || strings.Contains(style, "filled")
			switch fill := th.Node["fillcolor"]; {
			case fill == "":
				unset(n.GetStr, n.SafeSet, "style", th.Node["style"])
				unset(n.GetStr, n.SafeSet, "fontcolor", th.Node["fontcolor"])
			case !modelFilled:
				if style == "" {
					style = th.Node["style"]
				}
				if !strings.Contains(style, "filled") {
					style = strings.TrimPrefix(style+",filled", ",")
				}
				n.SafeSet("style", style, "")
				n.SafeSet("fillcolor", fill, "")
				unset(n.GetStr, n.SafeSet, "fontcolor", th.Node["fontcolor"])
			}
			typeset(n.GetStr, n.SafeSet, th.Node)
			for e, _ := graph.FirstOut(n); e != nil; e, _ = graph.NextOut(e) {
				apply(e.GetStr, e.SafeSet, th.Edge, "fontname", "fontsize")
				typeset(e.GetStr, e.SafeSet, th.Edge)
			}
		}
		// Clusters before the root. A subgraph answers GetStr with the root's
		// value for anything it never set itself, but graphviz paints it from
		// its own record, which is empty — measured as a black serif "kitty"
		// over an otherwise themed cluster. Read the clusters while the root is
		// still the model's, then theme the root.
		var clusters func(*cgraph.Graph)
		clusters = func(sg *cgraph.Graph) {
			for c, _ := sg.FirstSubGraph(); c != nil; c, _ = c.NextSubGraph() {
				apply(c.GetStr, c.SafeSet, th.Graph, "fontname", "fontsize")
				typeset(c.GetStr, c.SafeSet, th.Graph)
				clusters(c)
			}
		}
		clusters(graph)
		apply(graph.GetStr, graph.SafeSet, th.Graph, "fontname", "fontsize")
		typeset(graph.GetStr, graph.SafeSet, th.Graph)

		var err error
		d, err = layout.Render(ctx, g, graph)
		return err
	})
	return d, err
}

// ---------- pixels ----------

// A drawing is measured in points, a point is a seventy-second of an inch,
// and a picture is rendered at 96 of those pixels to the inch: the size the
// picture has always been rendered at. Measured, not assumed — the
// reference 672pt × 121pt picture came back 896 × 162 px at zoom 1, and
// 672 × 96/72 is 896.
const pxPerPt = 96.0 / 72.0
