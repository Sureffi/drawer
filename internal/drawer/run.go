// run.go — what one run of the binary knows: where claude is drawing, and
// what the terminal answered when asked.
//
// Built once, in Main, then carried down by value. Nothing below reads a
// package global and nothing below can write one, which is why a law can
// stand a run up with a literal instead of saving a variable and putting
// it back.

package drawer

import (
	"context"

	"github.com/sureffi/drawer/internal/term"
)

type run struct {
	at    place     // where claude is drawing: what a fence becomes is read from it
	geom  term.Geom // a cell in pixels, where the terminal reported one
	term  string    // the terminal's name, for -doctor
	theme *inForce  // the theme, derived when the first picture asks
}

// newRun is the run main hands down. The terminal's name is asked here, on
// every door, though only -doctor prints it: the walk that names it under
// tmux is the walk that finds every level of tmux, and the place read in the
// next breath is read from that walk. It costs a fork and a socket
// round-trip a level, which is why it is asked once, under the deadline.
func newRun(ctx context.Context, th *inForce) run {
	name := term.Name(ctx)
	return run{at: readPlace(), term: name, theme: th}
}

// place is where claude is drawing, as far as a picture is concerned: the
// facts what a fence becomes is read from, read once, in newRun.
type place struct {
	tty    bool      // claude's stdout is a terminal: term.ToTerminal
	tmux   bool      // a tmux is between claude and the terminal: TMUX
	screen bool      // GNU screen is: STY
	mosh   bool      // mosh is: term.Mosh
	bg     bool      // claude is a background job's worker: term.Background
	forced bool      // CLAUDE_CODE_FORCE_TERMINAL_IMAGES is set: term.Forced
	watch  term.View // a background job's viewers: term.Watching; read only where bg
}

// readPlace reads the facts. A variable, so that a law stands a run in the
// place it names: go test runs under the go command, whose stdout is a
// terminal at home and a pipe on CI, and a law that read it would send
// pictures into the developer's window. It is read after term.Name, whose
// walk finds the tmux client mosh would be above.
var readPlace = func() place {
	at := place{
		tty:    term.ToTerminal(),
		tmux:   term.Tmux(),
		screen: term.Screen(),
		mosh:   term.Mosh(),
		bg:     term.Background(),
		forced: term.Forced(),
	}
	if at.bg {
		at.watch = term.Watching()
	}
	return at
}

// probe asks the window how big it is. The columns come back, and where
// they came from; the cell's pixel size lands in the run. Where the
// terminal names no cell size the geometry is zero, and a picture is cut
// for pixel.AssumedCell.
func (r *run) probe() (int, term.WidthFrom) {
	cols, g, from := term.Size()
	r.geom = g
	return cols, from
}

// form is what a fence becomes on a screen: Claude Code's Image, or box
// drawing where no picture reaches (wall.go). Nobody asks for one: the
// place decides (elementForm).
type form uint8

const (
	formPicture form = iota
	formGlyphs
)
