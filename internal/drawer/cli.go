// cli.go — the offline doors. Every one of them works with no account, no
// pty and no live session, which is deliberate: this feature cost a lot of
// live calls to debug before they existed.

package drawer

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/sureffi/drawer/internal/pixel"
	"github.com/sureffi/drawer/internal/term"
	"github.com/sureffi/drawer/internal/theme"
)

// runFilePNG draws a DOT or SVG file, as tag says, the way a
// reply would show it in a terminal `width` cells wide with cells of `geom`
// pixels, and writes the picture to a file: a theme, or a picture, looked
// at without a session. Nonzero when there is no picture, with the reason
// on stderr.
func (r run) runFilePNG(ctx context.Context, tag, path, pngPath string, width int, geom term.Geom) int {
	src, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "drawer:", err)
		return 1
	}
	r.geom = geom
	png, p, err := r.cut(ctx, tag, string(src), width)
	if err != nil {
		fmt.Fprintln(os.Stderr, "drawer:", err)
		return 1
	}
	if err := os.WriteFile(pngPath, png, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "drawer:", err)
		return 1
	}
	how := ""
	if p.Rankdir != "" {
		how = ", laid out top-down to fit"
	}
	fmt.Printf("%s: %d×%d cells%s\n", pngPath, p.Cols, p.Rows, how)
	return 0
}

// runVersion is the -version door: the release this binary was built from,
// on the one line a script greps and a stranger reads. It writes to a
// writer for the same reason the doctor does — a law reads what it wrote,
// with nothing on the terminal in between.
func runVersion(w io.Writer) int {
	fmt.Fprintln(w, "drawer", version)
	return 0
}

// runDoctor is the -doctor door: what this binary sees, one fact per line.
// Every answer is read out of the same run a drawing is made from, so what it
// prints is what the module would be answered — which is the point.
// Nearly every question this tool gets asked is "why that drawing", and the
// facts around the module line are the ones the answer is made
// of.
//
// The window arrives as a call rather than being asked for inside: term.Size
// in the binary, and in a law a window nobody has, because go test runs
// under the go command and the go command's stdin is a terminal at home and
// a pipe on CI.
func (r run) runDoctor(ctx context.Context, w io.Writer, probe func() (int, term.Geom, term.WidthFrom)) int {
	cols, g, from := probe()
	r.geom = g
	r.doctor(ctx, w, cols, from)
	return 0
}

// doctor writes the facts. The window is handed in rather than asked
// for here: asking is the door's job, and a law can then stand this binary
// in a terminal that is not there. The theme is the one exception: it is
// derived here, the way the first picture of a session derives it, because
// a line that only read the flags would name a theme this run may never
// get.
//
// Run from a shell, the place is the shell's, where the module's is claude's:
// the output line, the job and the forcing are read off the parent either
// way.
func (r run) doctor(ctx context.Context, w io.Writer, cols int, from term.WidthFrom) {
	name := r.term
	if name == "" {
		name = "unknown"
	}
	fmt.Fprintln(w, "drawer:", version)
	fmt.Fprintln(w, "terminal:", name)
	fmt.Fprintln(w, "output:", yesNo(r.at.tty, "the terminal", "not the terminal (a file or a pipe)"))
	fmt.Fprintln(w, "tmux:", yesNo(r.at.tmux, "yes", "no"))
	fmt.Fprintln(w, "screen:", yesNo(r.at.screen, "yes", "no"))
	fmt.Fprintln(w, "mosh:", yesNo(r.at.mosh, "yes: it passes no picture", "no"))
	fmt.Fprintln(w, "job:", yesNo(r.at.bg, "background (CLAUDE_CODE_SESSION_KIND=bg), watched from "+r.at.watch.String(), "foreground"))
	fmt.Fprintln(w, "images forced:", forcedLine(r.at.forced, settingsEnv(settingsFiles(), forceKey)))
	fmt.Fprintf(w, "columns: %d (from %s)\n", cols, from)
	if r.geom.OK() {
		fmt.Fprintf(w, "cell: %dx%d px\n", r.geom.CellW, r.geom.CellH)
	} else {
		fmt.Fprintf(w, "cell: unknown: the terminal did not say; a picture is cut for %dx%d\n",
			pixel.AssumedCell.CellW, pixel.AssumedCell.CellH)
	}
	fmt.Fprintln(w, "module:", r.moduleLine())
	r.theme.get(ctx) // the answer is in the run afterwards, not in the value
	switch {
	case r.theme.file != "" && r.theme.readErr != nil:
		fmt.Fprintf(w, "theme: file %s (would not read: %s)\n", term.Printable(r.theme.file), term.Printable(firstLine(r.theme.readErr.Error())))
	case r.theme.file != "":
		fmt.Fprintln(w, "theme: file", term.Printable(r.theme.file))
	case r.theme.deriveErr != nil:
		fmt.Fprintf(w, "theme: graphviz's defaults (Claude Code's theme would not derive: %s)\n",
			term.Printable(firstLine(r.theme.deriveErr.Error())))
	default:
		fmt.Fprintln(w, "theme: Claude Code's", theme.ClaudeName())
	}
}

// moduleLine is the doctor's line for the hooks module's screens: what
// the element door draws here, and where it is glyphs, which rule of
// Claude Code's says so (elementForm).
func (r run) moduleLine() string {
	switch {
	case r.elementForm() == formPicture:
		return "picture, as Claude Code's Image"
	case r.at.tmux:
		return "glyphs: Claude Code draws no Image under tmux"
	case r.at.screen:
		return "glyphs: Claude Code draws no Image under screen"
	case r.at.mosh:
		return "glyphs: mosh passes no picture"
	case r.at.forced:
		return "glyphs: a window watching this job is behind tmux, screen or mosh, which no picture from it crosses"
	}
	return "glyphs: Claude Code draws no Image in a background job unless CLAUDE_CODE_FORCE_TERMINAL_IMAGES is set"
}

// forceKey is Claude Code's variable that makes it draw an Image where it
// would not.
const forceKey = "CLAUDE_CODE_FORCE_TERMINAL_IMAGES"

// forcedLine is the doctor's line for the forcing: the place's, and where
// the place says no, the settings that say yes. Run from a shell, the
// doctor's place is the shell's, and settings.json's env reaches claude
// and what claude starts — its hooks, its module's doors — and not the
// shell, so a reader who set it for claude in settings.json's env read
// "no" here while every hook saw it set.
func forcedLine(forced bool, inSettings string) string {
	switch {
	case forced:
		return "yes (" + forceKey + ")"
	case inSettings != "":
		return "not in this shell; set in " + term.Printable(inSettings) + ", which claude and its hooks get"
	}
	return "no"
}

// settingsFiles are the settings Claude Code reads an env block from, as
// far as a shell can name them: the user's, in CLAUDE_CONFIG_DIR or
// ~/.claude, and the project's in the directory the doctor was run in.
func settingsFiles() []string {
	var files []string
	dir := os.Getenv("CLAUDE_CONFIG_DIR")
	if dir == "" {
		if home, err := os.UserHomeDir(); err == nil {
			dir = filepath.Join(home, ".claude")
		}
	}
	if dir != "" {
		files = append(files, filepath.Join(dir, "settings.json"))
	}
	return append(files, filepath.Join(".claude", "settings.json"), filepath.Join(".claude", "settings.local.json"))
}

// settingsEnv is the first of the files whose env block sets key to
// something, or empty.
func settingsEnv(files []string, key string) string {
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var s struct {
			Env map[string]any `json:"env"`
		}
		if json.Unmarshal(b, &s) != nil {
			continue
		}
		if v, ok := s.Env[key]; ok && v != nil && fmt.Sprint(v) != "" {
			return f
		}
	}
	return ""
}

// yesNo is one of two words, as the condition says.
func yesNo(c bool, yes, no string) string {
	if c {
		return yes
	}
	return no
}
