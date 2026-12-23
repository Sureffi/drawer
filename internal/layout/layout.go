// layout.go — graphviz does the placing.
//
// The one door to graphviz, the scale from its inches to the terminal's
// cells, and the `plain` layout box drawing draws from: node centres and
// sizes, edge splines as point lists. Placing boxes so edges do not cross
// is the part that is genuinely hard and is already solved; everything
// after that answer is derived in cell space.

package layout

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/goccy/go-graphviz"
	"github.com/goccy/go-graphviz/cgraph"
)

// Door is the one way through to graphviz: it parses the source under the
// caller's context and hands the graph to fn, closing everything after it.
// A source with no graph in it parses to (nil, nil): graphviz reports
// nothing wrong because nothing was asked of it. Every caller dereferences
// the result, so the nil dies here — an empty ```dot fence is one the model
// opened and closed, not a diagram. graphviz.New registers into
// package-level maps and two at once are a fatal error; nothing here runs
// two, the binary being one process per fence. A layout measures about a
// millisecond.
//
// The context is spent at the door and nowhere deeper. Measured on
// go-graphviz v0.2.10: New, ParseBytes and Render all run a cancelled
// context to completion and hand back an answer, so a layout already under
// way cannot be called off — the wasm runs to its end. What a deadline
// therefore buys is that the next layout does not start, which for a caller
// laying out two orientations is the
// difference between late and never.
func Door(ctx context.Context, src string, fn func(ctx context.Context, g *graphviz.Graphviz, graph *cgraph.Graph) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	g, err := graphviz.New(ctx)
	if err != nil {
		return err
	}
	defer g.Close()
	graph, err := graphviz.ParseBytes([]byte(src))
	if err != nil {
		return err
	}
	if graph == nil {
		return errors.New("no graph in source")
	}
	defer graph.Close()
	return fn(ctx, g, graph)
}

// Orientations is the order a graph is tried in: as written, then top-down
// where it was not already, because rows scroll and columns run out.
func Orientations(src string) []cgraph.RankDir {
	if RankdirOf(src) == cgraph.TBRank {
		return []cgraph.RankDir{""}
	}
	return []cgraph.RankDir{"", cgraph.TBRank}
}

// rankdirRe reads the orientation out of the source text.
var rankdirRe = regexp.MustCompile(`(?i)rankdir\s*=\s*"?(TB|LR|BT|RL)"?`)

// RankdirOf reports the orientation a source asks for. graphviz exposes
// no getter for it, and the axis is what decides whether a gap measured
// in cells divides by columns-per-inch or rows-per-inch. Absent means TB,
// which is graphviz's own default.
func RankdirOf(src string) cgraph.RankDir {
	if m := rankdirRe.FindStringSubmatch(src); m != nil {
		return cgraph.RankDir(strings.ToUpper(m[1]))
	}
	return cgraph.TBRank
}

// Atof is a number as graphviz wrote it, or zero. Only graphviz's own
// output is read through here, so a field that is not a number is this
// parser reading the wrong field and not an error worth carrying.
func Atof(s string) float64 { v, _ := strconv.ParseFloat(s, 64); return v }
