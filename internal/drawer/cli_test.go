// cli_test.go — laws for the offline doors.

package drawer

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sureffi/drawer/internal/term"
	"github.com/sureffi/drawer/internal/theme"
)

// The offline picture is the reply's picture: cut to whole columns of the
// cell it was asked for.
func TestRunFilePNGWritesTheRepliesPicture(t *testing.T) {
	dir := t.TempDir()
	dot := dir + "/g.dot"
	png := dir + "/g.png"
	if err := os.WriteFile(dot, []byte("digraph { rankdir=LR; a -> b [label=\"x\"]; b -> c }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := (run{theme: &inForce{}}).runFilePNG(t.Context(), "dot", dot, png, 100, term.Geom{CellW: 10, CellH: 24}); code != 0 {
		t.Fatalf("runFilePNG exited %d", code)
	}
	b, err := os.ReadFile(png)
	if err != nil {
		t.Fatal(err)
	}
	w, h, err := pngSize(b)
	if err != nil {
		t.Fatal(err)
	}
	if w%10 != 0 || w > 1000 || h <= 0 {
		t.Errorf("picture is %dx%d px; want a whole number of 10px columns within 100", w, h)
	}
}

var pngMagic = []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}

// pngSize reads the dimensions out of the IHDR chunk, which is the first
// chunk of every PNG and holds them in its first eight bytes. Decoding the
// whole image to learn two numbers would cost the pixels twice.
func pngSize(png []byte) (int, int, error) {
	if len(png) < 24 || !bytes.Equal(png[:8], pngMagic) || string(png[12:16]) != "IHDR" {
		return 0, 0, errors.New("not a png")
	}
	w := int(binary.BigEndian.Uint32(png[16:20]))
	h := int(binary.BigEndian.Uint32(png[20:24]))
	if w <= 0 || h <= 0 {
		return 0, 0, errors.New("png has no size")
	}
	return w, h, nil
}

// The version line is what scripts/release.sh asks the binary it has just
// built, and what a stranger reads to say which release they are running.
// The linker writes the variable; a law that sets it reads the same line
// back out.
func TestVersionSaysTheReleaseItWasBuiltFrom(t *testing.T) {
	was := version
	version = "9.9.9-law"
	defer func() { version = was }()
	var b strings.Builder
	if code := runVersion(&b); code != 0 {
		t.Fatalf("-version exited %d", code)
	}
	if b.String() != "drawer 9.9.9-law\n" {
		t.Fatalf("-version said %q, want %q", b.String(), "drawer 9.9.9-law\n")
	}
}

// The door itself, not only the writing: it asks for the window and hands
// what came back down. The window is the one thing a law must not let it
// ask for real — go test runs under the go command, whose stdin is a
// terminal on the machine this was written on and a pipe on CI — so the
// probe is a parameter and this one answers with a window nobody has.
//
// TMUX is cleared for the same reason the window is handed in. A run built
// under a live tmux asks that tmux about its pane, so the law would read
// the developer's own multiplexer and answer differently on a machine that
// has one — and it would run somebody else's tmux to do it.
func TestTheDoctorDoorSaysTheWindowItWasHanded(t *testing.T) {
	t.Setenv("TERM", "xterm-kitty")
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_PANE", "")
	t.Setenv("HOME", t.TempDir())
	standAt(t, place{tty: true})
	probe := func() (int, term.Geom, term.WidthFrom) {
		return 120, term.Geom{CellW: 9, CellH: 20}, term.FromTTY
	}
	var b strings.Builder
	r := newRun(t.Context(), &inForce{th: &theme.Theme{}})
	if code := r.runDoctor(t.Context(), &b, probe); code != 0 {
		t.Fatalf("-doctor exited %d", code)
	}
	for _, want := range []string{
		"terminal: xterm-kitty",
		"output: the terminal",
		"columns: 120 (from tty)",
		"cell: 9x20 px",
		"tmux: no",
		"module: picture, as Claude Code's Image",
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("-doctor did not say %q:\n%s", want, b.String())
		}
	}
}

// -doctor is what a drawing is decided from, said out loud: the
// facts, one per line, then what they decide. Under a pipe there is no
// window to ask — the columns are the number nobody chose and the cell
// size is unknown. The screens are Claude Code's to draw on, and they get
// a picture.
//
// The window is handed in rather than probed: `go test` runs under the go
// command, and the go command's own stdin is a terminal on the machine this
// was written on and a pipe on CI, so a law that probed would read a
// different window in each place.
func TestDoctorSaysWhatTheModuleWouldGet(t *testing.T) {
	t.Setenv("TERM", "dumb")
	t.Setenv("TMUX", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("HOME", t.TempDir())
	var b strings.Builder
	newRun(t.Context(), &inForce{}).doctor(t.Context(), &b, 100, term.FromDefault)
	said := strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n")
	want := []string{
		"drawer: ",
		"terminal: dumb",
		"output: not the terminal (a file or a pipe)",
		"tmux: no",
		"screen: no",
		"mosh: no",
		"job: foreground",
		"images forced: no",
		"columns: 100 (from default)",
		"cell: unknown: the terminal did not say; a picture is cut for 9x20",
		"module: picture, as Claude Code's Image",
		"theme: Claude Code's dark",
	}
	if len(said) != len(want) {
		t.Fatalf("-doctor said %d lines, want %d:\n%s", len(said), len(want), b.String())
	}
	for i, w := range want {
		if !strings.HasPrefix(said[i], w) {
			t.Errorf("line %d is %q, want it to open %q", i+1, said[i], w)
		}
	}
}

// The theme line says which theme actually came out, and a -theme file that
// would not read says so there rather than taking the whole door down: the
// reader who ran -doctor is the reader whose theme is wrong. TMUX is
// cleared here too: the run this builds is a run in no multiplexer, and a
// law that read the developer's would fork his tmux to find out.
func TestDoctorSaysWhichThemeCameOut(t *testing.T) {
	t.Setenv("TERM", "dumb")
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_PANE", "")
	t.Setenv("HOME", t.TempDir())
	cases := []struct {
		name string
		th   *inForce
		want string
	}{
		{"a file that read", &inForce{th: &theme.Theme{}, file: "/themes/night.dot"},
			"theme: file /themes/night.dot"},
		{"a file that would not", &inForce{file: "/themes/gone.dot", readErr: errors.New("open /themes/gone.dot: no such file or directory")},
			"theme: file /themes/gone.dot (would not read: open /themes/gone.dot: no such file or directory)"},
		// A path is a string a reader typed once and a terminal obeys every
		// time it is printed; the tmux line learned this on the rig.
		{"a file whose name the terminal would obey", &inForce{file: "/themes/\x1b]0;pwned\x07gone.dot", readErr: errors.New("open /themes/\x1b]0;pwned\x07gone.dot: no such file or directory")},
			"theme: file /themes/]0;pwnedgone.dot (would not read: open /themes/]0;pwnedgone.dot: no such file or directory)"},
	}
	for _, c := range cases {
		var b strings.Builder
		newRun(t.Context(), c.th).doctor(t.Context(), &b, 100, term.FromDefault)
		line := ""
		for _, l := range strings.Split(b.String(), "\n") {
			if strings.HasPrefix(l, "theme: ") {
				line = l
			}
		}
		if line != c.want {
			t.Errorf("%s: theme line is %q, want %q", c.name, line, c.want)
		}
	}
}

// countingTmux puts a tmux on the PATH that writes down every command it is
// given and answers nothing. The file it writes is the count.
func countingTmux(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "asked")
	sh := "#!/bin/sh\nshift 2\necho \"$1\" >>" + log + "\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "tmux"), []byte(sh), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

// asked is what that tmux was asked to do, in order.
func asked(t *testing.T, log string) []string {
	t.Helper()
	b, err := os.ReadFile(log)
	if err != nil {
		return nil
	}
	return strings.Fields(string(b))
}

// captured stands a file where os.Stdout was and hands back what was
// written to it. These doors print by name to os.Stdout, and a law that let
// them would put a theme and a context line into go test's own output —
// which is a law shouting over the report it is part of.
func captured(t *testing.T) func() string {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "stdout-*")
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stdout
	os.Stdout = f
	t.Cleanup(func() { os.Stdout = was })
	return func() string {
		os.Stdout = was
		f.Close()
		b, err := os.ReadFile(f.Name())
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
}

// What a fence becomes, as the doctor says it, and where that is box
// drawing, which rule says so.
func TestTheDoctorSaysWhatAFenceBecomes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const behind = "a window watching this job is behind tmux, screen or mosh, which no picture from it crosses"
	for _, c := range []struct {
		name   string
		at     place
		module string
	}{
		{"a forced background job", place{tty: true, bg: true, forced: true},
			"module: picture, as Claude Code's Image"},
		{"a background job", place{tty: true, bg: true},
			"module: glyphs: Claude Code draws no Image in a background job unless CLAUDE_CODE_FORCE_TERMINAL_IMAGES is set"},
		{"a forced tmux pane", place{tty: true, tmux: true, forced: true},
			"module: glyphs: Claude Code draws no Image under tmux"},
		{"screen", place{tty: true, screen: true},
			"module: glyphs: Claude Code draws no Image under screen"},
		{"mosh", place{tty: true, mosh: true},
			"module: glyphs: mosh passes no picture"},
		{"a background job nobody watches", place{tty: true, bg: true, watch: term.ViewNobody},
			"module: glyphs: Claude Code draws no Image in a background job unless CLAUDE_CODE_FORCE_TERMINAL_IMAGES is set"},
		{"a forced background job watched from behind tmux", place{tty: true, bg: true, forced: true, watch: term.ViewBehind},
			"module: glyphs: " + behind},
		{"claude -p > file", place{},
			"module: picture, as Claude Code's Image"},
	} {
		var b strings.Builder
		(run{at: c.at, theme: &inForce{th: &theme.Theme{}}}).doctor(t.Context(), &b, 100, term.FromTTY)
		lines := strings.Split(b.String(), "\n")
		if !slices.Contains(lines, c.module) {
			t.Errorf("%s: -doctor did not say\n %q\nit said:\n%s", c.name, c.module, b.String())
		}
	}
}

// Run from a shell, the doctor's place is the shell's, and
// CLAUDE_CODE_FORCE_TERMINAL_IMAGES set for claude in settings.json's env
// reaches claude and its hooks and not the shell. The line says where it
// is set rather than "no".
func TestTheDoctorFindsTheForcingInTheSettings(t *testing.T) {
	dir := t.TempDir()
	user, project := filepath.Join(dir, "settings.json"), filepath.Join(dir, "project.json")
	os.WriteFile(user, []byte(`{"theme":"dark","env":{"DRAWER_THEME":"/x"}}`), 0o644)
	os.WriteFile(project, []byte(`{"env":{"CLAUDE_CODE_FORCE_TERMINAL_IMAGES":"1"}}`), 0o644)
	files := []string{filepath.Join(dir, "missing.json"), user, project}
	for _, c := range []struct {
		name   string
		forced bool
		files  []string
		want   string
	}{
		{"set where the doctor runs", true, files, "yes (CLAUDE_CODE_FORCE_TERMINAL_IMAGES)"},
		{"set in settings only", false, files, "not in this shell; set in " + project + ", which claude and its hooks get"},
		{"set nowhere", false, files[:2], "no"},
	} {
		if got := forcedLine(c.forced, settingsEnv(c.files, forceKey)); got != c.want {
			t.Errorf("%s: the line is %q, want %q", c.name, got, c.want)
		}
	}
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	if got := settingsFiles(); got[0] != user {
		t.Errorf("with CLAUDE_CONFIG_DIR set, the user's settings are read from %q", got[0])
	}
}

// -version and -show-theme need neither the terminal nor the multiplexer:
// one prints a linker variable and the other prints a theme. Building the
// run asks tmux which terminal is behind this pane, and that is a fork and
// a socket round-trip in front of a door whose whole job is to print a
// string — and on a tmux that has stopped answering, two seconds of it.
// Both answer before the run exists.
//
// The boundary is the point, so a door that does need the terminal stands
// beside them: -context reads the place it is describing, so it builds the
// run and asks.
//
// The rail's paint is the theme's user-message background as Claude Code
// resolves it: the settings name a custom theme, the custom theme's file
// lays its override over the stock palette, and -rail prints what came
// out. This is the chain the hooks module cannot walk itself — it sees
// only the theme's name — and the reason the door exists.
func TestRailPrintsTheCustomThemesUserMessageBackground(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DRAWER_THEME", "")
	if err := os.MkdirAll(filepath.Join(home, ".claude", "themes"), 0o755); err != nil {
		t.Fatal(err)
	}
	settings := []byte(`{"theme":"custom:law"}`)
	if err := os.WriteFile(filepath.Join(home, ".claude", "settings.json"), settings, 0o644); err != nil {
		t.Fatal(err)
	}
	custom := []byte(`{"base":"dark","overrides":{"userMessageBackground":"#0b1419"}}`)
	if err := os.WriteFile(filepath.Join(home, ".claude", "themes", "law.json"), custom, 0o644); err != nil {
		t.Fatal(err)
	}
	out := captured(t)
	code := Main([]string{"-rail"})
	if said := out(); code != 0 || said != "#0b1419\n" {
		t.Fatalf("-rail exited %d saying %q; want 0 and %q", code, said, "#0b1419\n")
	}
}

// This is also the one law that goes in through Main, so the ordering it
// asserts is the ordering the binary has and not one a caller arranged.
func TestTheDoorsThatNeedNoTerminalRunNoTmux(t *testing.T) {
	for _, c := range []struct {
		door string
		runs int
	}{
		{"-version", 0},
		{"-show-theme", 0},
		{"-rail", 0},
		{"-context", 1},
	} {
		log := countingTmux(t)
		t.Setenv("TERM", "xterm-256color")
		t.Setenv("TMUX", "/nowhere,1,0")
		t.Setenv("TMUX_PANE", "%0")
		t.Setenv("HOME", t.TempDir())
		t.Setenv("DRAWER_THEME", "")
		out := captured(t)
		code := Main([]string{c.door})
		said := out()
		if code != 0 {
			t.Errorf("%s exited %d", c.door, code)
		}
		if said == "" {
			t.Errorf("%s printed nothing", c.door)
		}
		if got := asked(t, log); len(got) != c.runs {
			t.Errorf("%s ran tmux %v; want %d times", c.door, got, c.runs)
		}
	}
}
