// drawer.go — the flags, and the one door each of them opens.
//
// Main is the whole of this package's surface: cmd/drawer hands it the
// arguments and makes its answer the exit status, so every door below can
// be reached from a law as readily as from a shell.
//
// The doors that print a string are called through Main in a law:
// cli_test.go stands -version, -show-theme and -context up that way and
// reads what came out, which is how the ordering below — the two doors that
// answer before there is a run to answer from — is held rather than
// described. The doors that cannot be called that way are the ones the flag
// set ends: it is named from os.Args[0] and parses with ExitOnError, so -h
// and a flag nobody recognises exit the process themselves, and a law that
// asked for either would take the test binary down with it. Every door
// stands on its own besides, and that is where the rest of the laws are.

package drawer

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sureffi/drawer/internal/term"
	"github.com/sureffi/drawer/internal/theme"
)

// layoutTimeout is how long one process may spend at graphviz's door: the
// bound on a wasm that has stopped answering, and on a tmux that has. A
// layout already under way runs to its end whatever this says: the context
// is read at graphviz's door, at tmux's and at the painter's, and nowhere
// deeper, so what the deadline buys is that the next door does not open.
// The -element door does not wait for a late layout: it answers the notice
// at the deadline and the process ends under it (answerBy).
const layoutTimeout = 10 * time.Second

// Main is the binary. The flag set is named for the binary and exits on a
// bad flag, exactly as flag.CommandLine does, so -h prints what it always
// printed.
func Main(args []string) int {
	fs := flag.NewFlagSet(os.Args[0], flag.ExitOnError)
	// The theme defaults from the environment, because that is how a setting
	// reaches a plugin: DRAWER_THEME, set for claude in settings.json's `env`
	// or the shell.
	elementDoor := fs.Bool("element", false, "act as the hooks module's drawer: one fence's source on stdin, its drawing on stdout as one JSON element (with -cols, -indent and -tag)")
	tag := fs.String("tag", "dot", "with -element: the fence's language, dot or svg")
	rail := fs.Bool("rail", false, "print the paint of a list's rail — the theme's user-message background — and exit")
	listDoor := fs.Bool("list", false, "act as the hooks module's list drawer: one list block on stdin, its rows on stdout as one JSON element (with -cols and -indent)")
	cols := fs.Int("cols", 0, "with -element: the screen's width in cells, as ui.render reports it (0 reads the window)")
	indent := fs.Int("indent", 0, "with -element: the columns the fence is indented by; the drawing is that much narrower")
	contextLine := fs.Bool("context", false, "print what a model should know about drawer, as a SessionStart hook hands it, and exit")
	dotPath := fs.String("dot", "", "with -png: the DOT file to draw")
	svgPath := fs.String("svg", "", "with -png: the SVG file to draw")
	width := fs.Int("width", 100, "the window's width in cells, for -png")
	pngOut := fs.String("png", "", "with -dot or -svg: write the picture here, as a reply would show it")
	cell := fs.String("cell", "10x24", "with -png: a terminal cell in pixels, WxH")
	themePath := fs.String("theme", os.Getenv("DRAWER_THEME"), "a theme file: DOT graph/node/edge defaults for a picture (DRAWER_THEME; default: Claude Code's own theme)")
	showTheme := fs.Bool("show-theme", false, "print the theme in force as DOT and exit: Claude Code's, or the file given with -theme")
	showVersion := fs.Bool("version", false, "print the version this binary was built from and exit")
	doctor := fs.Bool("doctor", false, "print what this binary sees — terminal, window, cell, what a fence becomes, theme, state — and exit")
	fs.Parse(args)

	// One deadline, derived here and threaded down: everything below draws
	// through the one door, and the process has this long to be at it.
	ctx, cancel := context.WithTimeout(context.Background(), layoutTimeout)
	defer cancel()

	// A theme a reply cannot read is the built-in one: the picture draws,
	// and the session opens. -doctor stands with it there, because it
	// is asked precisely when something is wrong and its own theme line is
	// where the reason belongs — exiting first would leave the reader with
	// none of the other facts. Everywhere else — -dot, -png —
	// a bad theme is an answer.
	var th *theme.Theme
	file, readErr := "", error(nil)
	// A leading ~/ is the reader's home: settings.json's env is literal —
	// no shell stands between it and this process — and a dotfiles tree
	// shared across usernames cannot name /home/<user>.
	if home, err := os.UserHomeDir(); err == nil {
		if rest, ok := strings.CutPrefix(*themePath, "~/"); ok {
			*themePath = filepath.Join(home, rest)
		}
	}
	if *themePath != "" {
		file = *themePath
		loaded, err := theme.Load(ctx, *themePath)
		if err != nil {
			if !*elementDoor && !*contextLine && !*doctor {
				fmt.Fprintln(os.Stderr, "drawer: theme:", err)
				return 1
			}
			readErr = err
		}
		th = loaded // nil where it would not read: Claude Code's, as before
	}

	inf := &inForce{th: th, file: file, readErr: readErr}

	// Four doors need neither the terminal nor the multiplexer, and
	// building the run asks tmux which terminal is behind this pane — a
	// fork and a socket round-trip in front of a door whose whole job is to
	// print a string. They answer before there is a run to answer from. The
	// cost of the ordering is that -show-theme now wins over -doctor where
	// somebody passed both, which nobody has a reason to. The two list
	// doors paint from the theme in force: a -theme file's seats where it
	// names them — node fill for the block rail, graph fontcolor for the
	// hairline, the seats ClaudeDOT writes the palette into — and Claude
	// Code's own palette everywhere the file does not say.
	switch {
	case *showVersion:
		return runVersion(os.Stdout)
	case *showTheme:
		fmt.Print(inf.get(ctx).Source)
		return 0
	case *rail:
		if th != nil && th.Fill() != "" {
			fmt.Println(th.Fill())
		} else {
			fmt.Println(theme.UserMessageBackground())
		}
		return 0
	case *listDoor:
		return runList(ctx, *cols, *indent, listInks(th))
	}

	r := newRun(ctx, inf)

	switch {
	case *doctor:
		return r.runDoctor(ctx, os.Stdout, term.Size)
	case *contextLine:
		fmt.Print(r.sessionContext())
	case (*dotPath != "" || *svgPath != "") && *pngOut != "":
		cw, ch := parseSize(*cell, 10, 24)
		tag, path := "dot", *dotPath
		if *svgPath != "" {
			tag, path = "svg", *svgPath
		}
		return r.runFilePNG(ctx, tag, path, *pngOut, *width, term.Geom{CellW: cw, CellH: ch})
	case *elementDoor:
		switch *tag {
		case "dot", "svg":
		default:
			*tag = "dot"
		}
		return r.runElement(ctx, *tag, *cols, *indent)
	default:
		fs.Usage()
		return 2
	}
	return 0
}

// version is the release this binary was built from. scripts/release.sh
// writes it in at link time with -X, so a binary a stranger downloaded can
// say which one it is; a build out of a checkout says dev, which is what it
// is.
var version = "dev"

// parseSize reads WxH, or hands back the default.
func parseSize(s string, dw, dh int) (int, int) {
	var w, h int
	if n, _ := fmt.Sscanf(s, "%dx%d", &w, &h); n == 2 && w > 0 && h > 0 {
		return w, h
	}
	return dw, dh
}
