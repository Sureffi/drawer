// mux_test.go — laws for the terminal behind tmux. The one command this
// file's subject runs is stubbed, so what is asserted is the judgement and
// not whether there is a tmux on this machine.

package term

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// stubTmux stands a tmux up that answers one question, and remembers what it
// was asked. The client it names has no pid, so the walk ends at it, and no
// client's environment is read off this machine.
func stubTmux(t *testing.T, answer string) *string {
	t.Helper()
	was := askTmux
	asked := new(string)
	askTmux = func(_ context.Context, socket string, args ...string) (string, error) {
		*asked = socket + " " + strings.Join(args, " ")
		if answer == "" {
			return "", nil
		}
		return "0 " + answer, nil
	}
	t.Cleanup(func() { askTmux = was })
	noClients(t)
	return asked
}

// noClients stands in for /proc: no client's environment can be read, and
// claude is on no tty a pane could own.
func noClients(t *testing.T) {
	t.Helper()
	procs(t)
	procEnv = func(int) (map[string]string, bool) { return nil, false }
	procParent = func(int) int { return 0 }
	clientTTY = func(int) string { return "" }
	claudeTTY = func() string { return "" }
}

// Under tmux TERM is tmux's own and names no terminal. The answer is the
// TERM of the client attached to this pane, which is what tmux itself knows
// and the environment does not: a server keeps the environment it was born
// in, so KITTY_WINDOW_ID reaches every client that ever attaches. Measured
// 2026-09-06: an alacritty attached to a kitty-born server was handed that
// mark and drew 576 tofu boxes.
func TestNameIsTheClientTmuxSaysIsAttached(t *testing.T) {
	for _, c := range []struct {
		name   string
		env    map[string]string
		answer string
		want   string
	}{
		{"no tmux: TERM is the terminal's own",
			map[string]string{"TERM": "xterm-ghostty", "KITTY_WINDOW_ID": "1"}, "", "xterm-ghostty"},
		{"a kitty client on a kitty-born server",
			map[string]string{"TERM": "tmux-256color", "TMUX": "/tmp/s,1,0", "TMUX_PANE": "%0", "KITTY_WINDOW_ID": "1"},
			"xterm-kitty", "xterm-kitty"},
		{"an alacritty client on that same server, mark and all",
			map[string]string{"TERM": "tmux-256color", "TMUX": "/tmp/s,1,0", "TMUX_PANE": "%3", "KITTY_WINDOW_ID": "1"},
			"alacritty", "alacritty"},
		{"a ghostty client, mark absent and irrelevant",
			map[string]string{"TERM": "tmux-256color", "TMUX": "/tmp/s,1,0", "TMUX_PANE": "%0"},
			"xterm-ghostty", "xterm-ghostty"},
		{"tmux would not say: TERM stands, and it names no terminal",
			map[string]string{"TERM": "tmux-256color", "TMUX": "/tmp/s,1,0", "TMUX_PANE": "%0", "KITTY_WINDOW_ID": "1"},
			"", "tmux-256color"},
		{"a pane with no name to ask about",
			map[string]string{"TERM": "tmux-256color", "TMUX": "/tmp/s,1,0", "GHOSTTY_RESOURCES_DIR": "/usr/share/ghostty"},
			"xterm-kitty", "tmux-256color"},
	} {
		for _, k := range []string{"TERM", "TMUX", "TMUX_PANE", "KITTY_WINDOW_ID", "GHOSTTY_RESOURCES_DIR"} {
			t.Setenv(k, c.env[k])
		}
		stubTmux(t, c.answer)
		if got := Name(t.Context()); got != c.want {
			t.Errorf("%s: the terminal is %q, want %q", c.name, got, c.want)
		}
	}
}

// The question is asked of this server, about this pane, and it is a read.
func TestTheTmuxQuestionIsScopedAndReadOnly(t *testing.T) {
	t.Setenv("TERM", "tmux-256color")
	t.Setenv("TMUX", "/tmp/tmux-1000/rig,9,0")
	t.Setenv("TMUX_PANE", "%7")
	asked := stubTmux(t, "alacritty")
	Name(t.Context())
	want := "/tmp/tmux-1000/rig display-message -p -t %7 #{client_pid} #{client_termname}"
	if *asked != want {
		t.Errorf("tmux was asked %q,\n                    want %q", *asked, want)
	}
}

// Outside tmux nothing is asked at all: TERM is the terminal's own and
// there is nobody in between to ask.
func TestNothingIsAskedOutsideTmux(t *testing.T) {
	t.Setenv("TERM", "xterm-kitty")
	t.Setenv("TMUX", "")
	asked := stubTmux(t, "alacritty")
	if got := Name(t.Context()); got != "xterm-kitty" {
		t.Errorf("the terminal is %q, want xterm-kitty", got)
	}
	if *asked != "" {
		t.Errorf("tmux was asked %q with no tmux in the way", *asked)
	}
}

// The socket is addressed directly, so a tmux command from here reaches
// this server whatever environment it inherits.
func TestTmuxSocketIsTheFirstFieldOfTMUX(t *testing.T) {
	t.Setenv("TMUX", "/tmp/tmux-1000/default,1234,0")
	if !Tmux() {
		t.Fatal("TMUX is set and Tmux() says no")
	}
	if got := TmuxSocket(); got != "/tmp/tmux-1000/default" {
		t.Errorf("socket is %q", got)
	}
	t.Setenv("TMUX", "")
	if Tmux() {
		t.Error("TMUX is unset and Tmux() says yes")
	}
}

// A tmux that will not let go of the pipe is not a tmux that gets to hold
// the hook. The stub exits at once and leaves a child on the pipe it
// inherited — a shell wrapper's shape — and without WaitDelay Wait reads
// that pipe until the child is done, which measured on eefabb0 as 20 s for
// a 2 s deadline. The name that comes back is TERM, tmux's own, which names
// no terminal, and -doctor prints it as it is.
func TestATmuxHoldingThePipeIsNotAnAnswer(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tmux"),
		[]byte("#!/bin/sh\nsleep 30 &\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// ahead of the PATH, not instead of it: the stub has to be the tmux
	// that runs, and it still needs a shell with a sleep in it.
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("TERM", "tmux-256color")
	t.Setenv("TMUX", "/nowhere,1,0")
	t.Setenv("TMUX_PANE", "%0")
	start := time.Now()
	got := Name(t.Context())
	if d := time.Since(start); d > muxTimeout {
		t.Errorf("Name() came back after %v; the deadline is %v", d, muxTimeout)
	}
	if got != "tmux-256color" {
		t.Errorf("the terminal is %q; a tmux that never answered leaves TERM standing", got)
	}
}

// wedgedTmux puts a tmux on the PATH that never finishes: it opens a fifo
// nobody will ever write to, which is a tmux server that has stopped
// answering seen from here. Nothing is forked — the blocked process is the
// direct child — so the only thing that can end it is the deadline.
func wedgedTmux(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	fifo := filepath.Join(dir, "never")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("no fifo to wedge on here: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tmux"),
		[]byte("#!/bin/sh\nexec cat "+fifo+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// The one question this file asks runs on the caller's clock, narrowed to
// muxTimeout — not on a fresh one. A hook has a deadline for everything it
// draws, and a name asked for on a clock of its own is time the drawing
// does not get: 150 ms of context is 150 ms of tmux, and a context already
// over asks nothing at all. TERM stands in both, which names no terminal,
// and -doctor prints it as it is.
func TestTheNameIsAskedOnWhatTheCallerHasLeft(t *testing.T) {
	wedgedTmux(t)
	t.Setenv("TERM", "tmux-256color")
	t.Setenv("TMUX", "/nowhere,1,0")
	t.Setenv("TMUX_PANE", "%0")
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	got := Name(ctx)
	switch d := time.Since(start); {
	case d > muxTimeout/2:
		t.Errorf("Name under a 150ms context came back after %v; tmux's own clock is %v", d, muxTimeout)
	case d < 100*time.Millisecond:
		t.Errorf("Name came back after %v; the wedged tmux was never waited on at all", d)
	}
	if got != "tmux-256color" {
		t.Errorf("the terminal is %q; a tmux that never answered leaves TERM standing", got)
	}

	over, stop := context.WithCancel(t.Context())
	stop()
	start = time.Now()
	got = Name(over)
	if d := time.Since(start); d > 250*time.Millisecond {
		t.Errorf("Name under a context already over took %v; there was no time to spend", d)
	}
	if got != "tmux-256color" {
		t.Errorf("the terminal is %q with no time to ask; TERM stands", got)
	}
}

// nastyTmux is a tmux that answers with an OSC title, a clear-screen, a
// kitty graphics escape and a megabyte of filler. Not a hypothetical: the
// answer to `#{client_termname}` is whatever the client's TERM holds, and
// TERM is set by whoever started the terminal.
func nastyTmux(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	sh := "#!/bin/sh\n" +
		"printf '0 \\033]0;pwned\\007\\033[2J\\033_Ga=T;x\\033\\\\'\n" +
		"s=0123456789abcdef\ni=0\n" +
		"while [ $i -lt 16 ]; do s=$s$s; i=$((i+1)); done\n" +
		"printf '%s\\n' \"$s\"\n"
	if err := os.WriteFile(filepath.Join(dir, "tmux"), []byte(sh), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// What tmux says is another program's stdout on its way to a reader's
// screen, so it is bounded on the way in and made printable on the way out.
// Measured: a stub answering an OSC title, a clear-screen and a kitty
// graphics escape had -doctor run all three against the terminal it was
// reporting on, and a stub answering 256 MB had drawer print 536 MB.
func TestWhatTmuxSaysIsBoundedAndPrintable(t *testing.T) {
	nastyTmux(t)
	noClients(t)
	t.Setenv("TERM", "tmux-256color")
	t.Setenv("TMUX", "/nowhere,1,0")
	t.Setenv("TMUX_PANE", "%0")
	got := Name(t.Context())
	if strings.ContainsAny(got, "\x1b\x07\n") {
		t.Errorf("the terminal's name carries an escape: %q", got)
	}
	if len(got) > printableMax {
		t.Errorf("the terminal's name is %d bytes; the line's worth is %d", len(got), printableMax)
	}
	if got == "" || got == "tmux-256color" {
		t.Errorf("the answer was dropped whole rather than cleaned: %q", got)
	}
}

// A TERM set to nothing names no terminal, so it falls through to the
// parent exactly as an absent one does. env's rule is the other one — a
// variable somebody set to nothing is an answer there — and it is TMUX's,
// where an empty value means there is no multiplexer and asking claude
// about it would find the one claude was started under.
//
// The two rules were one for a while, and a hook whose TERM had been
// scrubbed to empty rather than removed lost the terminal it could have
// read from /proc.
func TestABlankTERMIsNotAnAnswer(t *testing.T) {
	parent := parentEnv("TERM")
	if parent == "" {
		t.Skip("this process's parent carries no TERM to fall through to")
	}
	t.Setenv("TMUX", "")
	t.Setenv("TERM", "")
	if got := Name(t.Context()); got != parent {
		t.Errorf("a blank TERM answered %q; the parent's environment says %q", got, parent)
	}
	if got := env("TERM"); got != "" {
		t.Errorf("env answered %q for a variable set to nothing", got)
	}
}

// servers stands up a tmux per socket: what each answers to the client
// question, and what list-panes finds. Every question is written down.
func servers(t *testing.T, client map[string]string, panes map[string]string) *[]string {
	t.Helper()
	was := askTmux
	asked := new([]string)
	askTmux = func(_ context.Context, socket string, args ...string) (string, error) {
		*asked = append(*asked, socket+" "+strings.Join(args, " "))
		switch args[0] {
		case "display-message":
			return client[socket], nil
		case "list-panes":
			return panes[socket], nil
		}
		return "", nil
	}
	t.Cleanup(func() { askTmux = was })
	return asked
}

// clients stands in for /proc with the environments of the processes a law
// names by pid, each one's parent pid+1000, and each client on the pty
// numbered as its pid.
func clients(t *testing.T, envs map[int]map[string]string) {
	t.Helper()
	procs(t)
	procEnv = func(pid int) (map[string]string, bool) {
		e, ok := envs[pid]
		return e, ok
	}
	procParent = func(pid int) int { return pid + 1000 }
	clientTTY = func(pid int) string { return "/dev/pts/" + strconv.Itoa(pid) }
	claudeTTY = func() string { return "/dev/pts/1" }
}

// procs puts every /proc reader back after the law, and stands no tmux
// server up anywhere until a law says so.
func procs(t *testing.T) {
	t.Helper()
	env, up, comm, sock, tty, me := procEnv, procParent, procComm, listening, clientTTY, claudeTTY
	procComm = func(int) string { return "" }
	listening = func(int) string { return "" }
	t.Cleanup(func() {
		procEnv, procParent, procComm, listening, clientTTY, claudeTTY = env, up, comm, sock, tty, me
	})
}

// A tmux inside a tmux: the inner client's TERM is the outer tmux's own,
// and the client's environment names the outer server and the pane it runs
// in, which is asked the same question. The terminal is the last client's
// TERM, and the levels are every server, innermost first. Measured
// 2026-10-08, tmux 3.7c, kitty 0.48.2: the inner client answered
// tmux-256color and the outer xterm-kitty.
func TestTheWalkClimbsToTheTerminal(t *testing.T) {
	t.Setenv("TERM", "tmux-256color")
	t.Setenv("TMUX", "/in,1,0")
	t.Setenv("TMUX_PANE", "%0")
	asked := servers(t, map[string]string{"/in": "111 tmux-256color", "/out": "222 xterm-kitty"},
		map[string]string{"/out": "%9"})
	clients(t, map[int]map[string]string{
		111: {"TMUX": "/out,7,0", "TMUX_PANE": "%9", "TERM": "tmux-256color"},
		222: {"TERM": "xterm-kitty"},
	})
	if got := Name(t.Context()); got != "xterm-kitty" {
		t.Errorf("the terminal is %q, want the outer client's xterm-kitty", got)
	}
	want := []Level{{"/in", "%0"}, {"/out", "%9"}}
	if got := Levels(); !slices.Equal(got, want) {
		t.Errorf("the levels are %v, want %v", got, want)
	}
	wantAsked := []string{
		"/in display-message -p -t %0 #{client_pid} #{client_termname}",
		"/out list-panes -a -f #{==:#{pane_tty},/dev/pts/111} -F #{pane_id}",
		"/out display-message -p -t %9 #{client_pid} #{client_termname}",
	}
	if !slices.Equal(*asked, wantAsked) {
		t.Errorf("tmux was asked %q,\nwant %q", *asked, wantAsked)
	}
}

// Where the outer tmux will not say, the name is the inner client's, which
// is tmux's own and names no terminal, and -doctor prints it as it is.
// That holds whether it is the pane or the client the outer tmux would not
// name.
func TestAWalkThatStopsInsideATmuxNamesNoTerminal(t *testing.T) {
	t.Setenv("TERM", "tmux-256color")
	t.Setenv("TMUX", "/in,1,0")
	t.Setenv("TMUX_PANE", "%0")
	for _, panes := range []map[string]string{nil, {"/out": "%9"}} {
		servers(t, map[string]string{"/in": "111 tmux-256color"}, panes)
		clients(t, map[int]map[string]string{111: {"TMUX": "/out,7,0", "TMUX_PANE": "%9"}})
		if got := Name(t.Context()); got != "tmux-256color" {
			t.Errorf("outer panes %v: the terminal is %q; a walk that stopped inside a tmux names that tmux", panes, got)
		}
	}
}

// A nested client is started with TMUX unset — tmux refuses to start inside
// a tmux otherwise — so its own environment does not say where it is. The
// shell it was typed into does: /proc shows the environment that shell was
// started with, TMUX and all, whatever it unset since.
func TestTheOuterTmuxIsFoundAboveTheClient(t *testing.T) {
	t.Setenv("TERM", "tmux-256color")
	t.Setenv("TMUX", "/in,1,0")
	t.Setenv("TMUX_PANE", "%0")
	servers(t, map[string]string{"/in": "111 tmux-256color", "/out": "222 xterm-kitty"},
		map[string]string{"/out": "%9"})
	clients(t, map[int]map[string]string{
		111:  {"TMUX": "", "TERM": "tmux-256color"},
		1111: {"TERM": "tmux-256color"},
		2111: {"TMUX": "/out,7,0", "TMUX_PANE": "%9"},
		222:  {},
	})
	if got := Name(t.Context()); got != "xterm-kitty" {
		t.Errorf("the terminal is %q, want the outer client's xterm-kitty", got)
	}
	if got := Levels(); !slices.Equal(got, []Level{{"/in", "%0"}, {"/out", "%9"}}) {
		t.Errorf("the levels are %v", got)
	}
}

// A client exec'd from the shell in its pane has no shell above it: its
// environment is the one it was exec'd with, TMUX unset, and its parent is
// the outer server. The server is found by what it is and reached by the
// socket it listens on. Measured 2026-10-08, tmux 3.7c: `unset TMUX; exec
// tmux -L in attach` left exactly that.
func TestTheOuterServerIsFoundByWhatItIs(t *testing.T) {
	t.Setenv("TERM", "tmux-256color")
	t.Setenv("TMUX", "/in,1,0")
	t.Setenv("TMUX_PANE", "%0")
	servers(t, map[string]string{"/in": "111 tmux-256color", "/out": "222 xterm-kitty"},
		map[string]string{"/out": "%9"})
	clients(t, map[int]map[string]string{111: {"TERM": "tmux-256color"}, 222: {}})
	procComm = func(pid int) string {
		if pid == 1111 {
			return "tmux: server"
		}
		return "bash"
	}
	listening = func(pid int) string {
		if pid == 1111 {
			return "/out"
		}
		return ""
	}
	if got := Name(t.Context()); got != "xterm-kitty" {
		t.Errorf("the terminal is %q, want the outer client's xterm-kitty", got)
	}
	if got := Levels(); !slices.Equal(got, []Level{{"/in", "%0"}, {"/out", "%9"}}) {
		t.Errorf("the levels are %v", got)
	}
}

// A TMUX in the environment is not a tmux in the way. A terminal started
// from a tmux pane hands its shell that pane's TMUX, and a tmux started in
// that terminal has a client whose environment names a server it is not
// inside. The client's tty is on no pane of that server, so it is no
// level, and the client's own TERM is the terminal's.
func TestATmuxTheClientIsNotOnIsNoLevel(t *testing.T) {
	t.Setenv("TERM", "tmux-256color")
	t.Setenv("TMUX", "/in,1,0")
	t.Setenv("TMUX_PANE", "%0")
	servers(t, map[string]string{"/in": "111 xterm-kitty", "/elsewhere": "333 alacritty"}, nil)
	clients(t, map[int]map[string]string{111: {"TMUX": "/elsewhere,7,0", "TMUX_PANE": "%2"}})
	if got := Name(t.Context()); got != "xterm-kitty" {
		t.Errorf("the terminal is %q, want the client's own xterm-kitty", got)
	}
	if got := Levels(); !slices.Equal(got, []Level{{"/in", "%0"}}) {
		t.Errorf("the levels are %v; the server the client is not on is not one of them", got)
	}
}

// A pane nobody named is found by the tty claude is on, with tmux's own
// filter, and the outer levels are always found that way. Measured on tmux
// 3.7c: list-panes -a -f '#{==:#{pane_tty},/dev/pts/22}' answered %0 for
// that pane.
func TestAPaneNobodyNamedIsFoundByItsTTY(t *testing.T) {
	t.Setenv("TERM", "tmux-256color")
	t.Setenv("TMUX", "/in,1,0")
	t.Setenv("TMUX_PANE", "")
	os.Unsetenv("TMUX_PANE")
	if parentEnv("TMUX_PANE") != "" {
		t.Skip("this process's parent carries a TMUX_PANE the law cannot take away")
	}
	asked := servers(t, map[string]string{"/in": "111 tmux-256color", "/out": "222 xterm-ghostty"},
		map[string]string{"/in": "%4", "/out": "%6"})
	clients(t, map[int]map[string]string{111: {"TMUX": "/out,7,0", "TMUX_PANE": "%6"}, 222: {}})
	if got := Name(t.Context()); got != "xterm-ghostty" {
		t.Errorf("the terminal is %q, want xterm-ghostty", got)
	}
	want := []Level{{"/in", "%4"}, {"/out", "%6"}}
	if got := Levels(); !slices.Equal(got, want) {
		t.Errorf("the levels are %v, want %v", got, want)
	}
	for _, q := range []string{
		"/in list-panes -a -f #{==:#{pane_tty},/dev/pts/1} -F #{pane_id}",
		"/out list-panes -a -f #{==:#{pane_tty},/dev/pts/111} -F #{pane_id}",
	} {
		if !slices.Contains(*asked, q) {
			t.Errorf("tmux was not asked %q; it was asked %q", q, *asked)
		}
	}
}

// A tty is put inside a tmux format, so only a device's name goes there:
// a comma or a brace would be tmux syntax. And an answer that is not one
// pane id — two panes run together, or a tmux that said something else —
// is no pane to write to.
func TestOnlyADeviceNameIsPutInAFormat(t *testing.T) {
	t.Setenv("TERM", "tmux-256color")
	t.Setenv("TMUX", "/in,1,0")
	t.Setenv("TMUX_PANE", "")
	os.Unsetenv("TMUX_PANE")
	if parentEnv("TMUX_PANE") != "" {
		t.Skip("this process's parent carries a TMUX_PANE the law cannot take away")
	}
	for _, c := range []struct{ tty, answer string }{
		{"/dev/pts/1,}#{pane_id}", "%4"},
		{"pipe:[1234]", "%4"},
		{"/dev/pts/1", "%4%5"},
		{"/dev/pts/1", "no server running"},
	} {
		asked := servers(t, nil, map[string]string{"/in": c.answer})
		clients(t, nil)
		claudeTTY = func() string { return c.tty }
		Name(t.Context())
		if got := Levels(); len(got) != 1 || got[0].Pane != "" {
			t.Errorf("tty %q answered %q: levels %v, want one level with no pane", c.tty, c.answer, got)
		}
		for _, q := range *asked {
			if strings.Contains(q, "list-panes") && !ttyPath.MatchString(c.tty) {
				t.Errorf("tty %q was put in a format: %q", c.tty, q)
			}
		}
	}
}

// The walk is bounded: a client whose environment always names one more
// tmux is walked maxLevels deep and no further, and a server met twice is
// a loop and ends it.
func TestTheWalkIsBounded(t *testing.T) {
	t.Setenv("TERM", "tmux-256color")
	t.Setenv("TMUX", "/s0,1,0")
	t.Setenv("TMUX_PANE", "%0")
	was := askTmux
	askTmux = func(_ context.Context, socket string, args ...string) (string, error) {
		if args[0] == "list-panes" {
			return "%1", nil
		}
		n, _ := strconv.Atoi(strings.TrimPrefix(socket, "/s"))
		return strconv.Itoa(100+n) + " tmux-256color", nil
	}
	t.Cleanup(func() { askTmux = was })
	clients(t, nil)
	procEnv = func(pid int) (map[string]string, bool) {
		return map[string]string{"TMUX": "/s" + strconv.Itoa(pid-99) + ",1,0", "TMUX_PANE": "%1"}, true
	}
	Name(t.Context())
	if got := Levels(); len(got) != maxLevels {
		t.Errorf("an endless chain was walked %d deep, want %d", len(got), maxLevels)
	}
	procEnv = func(int) (map[string]string, bool) {
		return map[string]string{"TMUX": "/s0,1,0", "TMUX_PANE": "%1"}, true
	}
	Name(t.Context())
	if got := Levels(); len(got) != 1 {
		t.Errorf("a client inside its own server was walked to %v", got)
	}
}

// Levels hands on the walk only where it started from the environment this
// process still has. A TMUX that changed since is another tmux, and the
// answer is the one level the environment names.
func TestLevelsAreTheWalkFromThisEnvironment(t *testing.T) {
	t.Setenv("TERM", "tmux-256color")
	t.Setenv("TMUX", "/in,1,0")
	t.Setenv("TMUX_PANE", "%0")
	servers(t, map[string]string{"/in": "111 tmux-256color", "/out": "222 xterm-kitty"}, map[string]string{"/out": "%9"})
	clients(t, map[int]map[string]string{111: {"TMUX": "/out,7,0", "TMUX_PANE": "%9"}, 222: {}})
	Name(t.Context())
	if got := Levels(); len(got) != 2 {
		t.Fatalf("the walk found %v", got)
	}
	t.Setenv("TMUX", "/elsewhere,1,0")
	if got := Levels(); !slices.Equal(got, []Level{{"/elsewhere", "%0"}}) {
		t.Errorf("the levels are %v; the walk was from another TMUX", got)
	}
	t.Setenv("TMUX", "")
	if got := Levels(); got != nil {
		t.Errorf("no tmux has levels %v", got)
	}
}

// The parent is read past the command name, which is in parentheses and
// may hold spaces and parentheses of its own. This process's parent is the
// test binary's, which the runtime knows.
func TestTheParentIsReadFromStat(t *testing.T) {
	if _, err := os.Stat("/proc/self/stat"); err != nil {
		t.Skip("no /proc here")
	}
	if got := procParent(os.Getpid()); got != os.Getppid() {
		t.Errorf("the parent read from /proc is %d, the runtime says %d", got, os.Getppid())
	}
	if env, ok := procEnv(os.Getpid()); !ok || env["PATH"] != os.Getenv("PATH") {
		t.Errorf("this process's environment read from /proc has PATH %q, ok=%v", env["PATH"], ok)
	}
}

// A process that listens on a unix socket is reached by its path, read
// from its descriptors and /proc/net/unix. This process listens on one of
// its own here, which is what a tmux server does on its socket.
func TestTheListeningSocketIsReadFromProc(t *testing.T) {
	if _, err := os.Stat("/proc/net/unix"); err != nil {
		t.Skip("no /proc/net/unix here")
	}
	path := filepath.Join(t.TempDir(), "server")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Skipf("no unix socket here: %v", err)
	}
	defer l.Close()
	if got := listening(os.Getpid()); got != path {
		t.Errorf("the socket this process listens on read as %q, want %q", got, path)
	}
}
