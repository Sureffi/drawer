// mux.go — tmux, between the parent and the terminal.
//
// tmux is the one thing in this wire that both hides the terminal and holds
// its escapes back, so three facts about it are wanted: that it is there,
// how many of it there are, and which terminal is behind the last. The
// picture reads the first two; the name is -doctor's. That it is there
// is read out of the environment. The rest is asked of tmux — read-only,
// one exec a level, never a byte down the tty, because a hook writes to a
// tty it cannot read a reply from and a probe that needs an answer is not
// available on this path at all.
//
// Measured 2026-09-06, tmux 3.7b on archbox, kitty 0.48.1 and ghostty
// 1.3.1-arch2, in an attached pane:
//
//   - a pane's TERM is tmux's own, tmux-256color, and so is TERM_PROGRAM,
//     which tmux sets to "tmux" over ghostty's own "ghostty". Neither names
//     the terminal any more.
//   - an attached pane's TIOCGWINSZ carries the real window's pixel size:
//     kitty at 100x40 answered 1000x880 through tmux exactly as it did
//     without it, so the cell size a picture is cut to is unchanged. (A
//     detached session answers 1280x768 for 80x24, which is nobody's cell;
//     the parent of a hook is an attached claude, so that answer is not on
//     this path.)
//
// The mark is not the terminal. kitty's KITTY_WINDOW_ID and ghostty's
// GHOSTTY_RESOURCES_DIR do survive into a pane — but they are the tmux
// SERVER's environment, and a server keeps the environment it was born in
// for every client that ever attaches to it. Measured 2026-09-06: a tmux
// server started in a kitty, attached from an alacritty, handed the
// alacritty KITTY_WINDOW_ID, and drawer drew 576 tofu boxes where the
// picture was. Under tmux the marks are not read at all.
//
// What is read instead is tmux's own answer about the client attached to
// this pane:
//
//	tmux -S <socket> display-message -p -t <pane> '#{client_pid} #{client_termname}'
//
// which is that client's TERM — "xterm-kitty" from a kitty, "alacritty" from
// an alacritty — the same kind of name TERM is outside tmux. The pid is the
// way out of a tmux inside a tmux: that client's TERM is the outer tmux's
// own, and its environment names the outer server and pane, which are
// asked the same question in turn. One exec per level, under tmux only;
// Name is asked once by the run every door is built from, the name is
// carried in the run from there, and the levels the walk found are what
// Levels hands pixel.
//
// Where tmux will not answer — no client attached, no tmux on the PATH — the
// answer is empty and TERM, tmux's own, stands. That names no terminal,
// and -doctor prints it as it is; nothing that draws reads the name.

package term

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// env is one variable as this process's parent chain has it: the hook's own
// environment first, then claude's, which is where anything CC scrubbed is
// still readable. A variable somebody set to nothing is an answer and stops
// there — only one that is not there at all is asked of the parent.
//
// That rule is TMUX's and TMUX_PANE's, which is all this file asks for.
// TERM's is the other one and lives in Name: a TERM set to nothing names
// no terminal, so a blank one falls through to the parent as an absent one
// does.
func env(key string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return parentEnv(key)
}

// Tmux says whether tmux stands between the parent and the terminal. TMUX
// is set in every pane tmux owns and nowhere else.
func Tmux() bool { return env("TMUX") != "" }

// TmuxSocket is the server's socket, the first field of TMUX. Addressing
// the server by socket rather than by the variable means a command run
// from here reaches this server whatever its own environment says.
func TmuxSocket() string {
	s, _, _ := strings.Cut(env("TMUX"), ",")
	return s
}

// TmuxPane is the pane the parent is in, for a command scoped to it. It is
// made printable on the way out because it is put on a line a reader reads
// — the tee's note, -doctor's tmux fact — as well as on a command line.
func TmuxPane() string { return Printable(env("TMUX_PANE")) }

// printableMax is a line's worth. A terminal's name is a dozen bytes and an
// option's value is three; anything past this is not an answer to the
// question that was asked.
const printableMax = 200

// Printable is a string another program said, made fit to print. tmux hands
// back whatever the client's TERM or the pane's option happens to hold, and
// that goes into a note, onto -doctor's terminal: line, and through CC's
// display wire: measured, a stub answering an OSC title, a clear-screen and
// a kitty graphics escape had -doctor run all three against the reader's
// terminal. Control bytes and escapes are dropped rather than shown,
// because there is nothing in them a reader asked for, and what is left is
// cut to a line.
func Printable(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			continue
		}
		if b.Len()+utf8.RuneLen(r) > printableMax {
			break
		}
		b.WriteRune(r)
	}
	return b.String()
}

// muxMaxOut bounds what tmux is allowed to say. This is another program's
// stdout arriving in a hook's memory: measured, a stub that answered with
// 256 MB had drawer hold and print 536 MB of it. Four kilobytes is a
// thousand times more than any answer this asks for.
const muxMaxOut = 4 << 10

// capped is a buffer that stops. What is past the bound is dropped and not
// kept, and the writer is still told it all went in, so a tmux that answers
// with a megabyte finishes rather than dying on a closed pipe.
type capped struct{ b []byte }

func (c *capped) Write(p []byte) (int, error) {
	if n := muxMaxOut - len(c.b); n > 0 {
		if n > len(p) {
			n = len(p)
		}
		c.b = append(c.b, p[:n]...)
	}
	return len(p), nil
}

func (c *capped) String() string { return string(c.b) }

// muxTimeout bounds the one question this file asks. tmux answers on a
// local socket in single-digit milliseconds or it is not answering, and a
// hook waiting on it is CC not painting.
const muxTimeout = 2 * time.Second

// muxWaitDelay bounds what is left after the deadline: killing the process
// does not close the pipe a child of it is still holding, and Wait reads
// that pipe until somebody does. A tmux wrapper that forks is the usual
// shape, and measured on eefabb0 it turned this two-second question into a
// twenty-second one. The delay runs from the command being over, so it
// costs nothing on a tmux that answers.
const muxWaitDelay = muxTimeout / 4

// askTmux is the one command this file runs, as a variable so a law can
// stand a tmux up without one. Read-only: display-message -p prints a
// format and changes nothing. What it says is bounded on the way in and
// made printable on the way out: it is another program's stdout, and it
// ends up on a reader's screen. Its stderr is nowhere. A tmux that failed
// says so in the error, and one that never answered says it ran out of
// time; the walk keeps that one against the server (Unanswered), so that
// nothing later in the same process waits on it a second time.
//
// The deadline is derived from the caller's, not from nothing: this is
// another process on the far side of a socket, and a question asked on its
// own clock is a question that can outlive the drawing it was asked for.
// Two seconds is what tmux gets, and never more than what is left of the
// process.
var askTmux = func(ctx context.Context, socket string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, muxTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "tmux",
		append([]string{"-S", socket}, args...)...)
	cmd.WaitDelay = muxWaitDelay
	var out capped
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("no answer in %v: %w", muxTimeout, ctx.Err())
		}
		return "", err
	}
	return Printable(strings.TrimSpace(out.String())), nil
}

// Level is one tmux between claude and the terminal: the server, by its
// socket, and the pane in it that whatever is inside — claude, or the
// client of the tmux inside this one — is running in.
type Level struct{ Socket, Pane string }

// maxLevels bounds the walk outward. Two levels is the nesting anybody
// runs; four is room for a reader who runs three, and the bound is what
// keeps a client whose environment points back the way it came from
// being walked for ever.
const maxLevels = 4

// walked is what the last walk found, for Levels to hand on. The walk is
// made where the name is asked, once per run, because the question that
// names the terminal is the same question that finds the next tmux out:
// one exec per level answers both.
var walked struct {
	sync.Mutex
	key string // the TMUX and TMUX_PANE the walk started from
	found
}

// found is what one walk found: the levels, innermost first; the name the
// last client gave; that client's pid, which is on the terminal's side of
// every tmux; and the servers it asked and had no answer from, by socket.
type found struct {
	levels []Level
	name   string
	client int
	mute   map[string]error
}

// muxKey is what a walk started from. Levels answers with the walk only
// where it started from the environment this process still has.
func muxKey() string { return env("TMUX") + "\x00" + env("TMUX_PANE") }

// Levels is every tmux between claude and the terminal, innermost first,
// as the walk behind Name found them. Nil where there is no tmux. Where
// Name has not walked them, it is the one level the environment names,
// with its pane as TMUX_PANE has it — which is what this answered before
// there was a walk, and is never more than one level.
func Levels() []Level {
	if !Tmux() {
		return nil
	}
	walked.Lock()
	defer walked.Unlock()
	if walked.key == muxKey() && len(walked.levels) > 0 {
		return slices.Clone(walked.levels)
	}
	return []Level{{Socket: TmuxSocket(), Pane: TmuxPane()}}
}

// behindTmux names the terminal a pane is really in, walking outward one
// tmux at a time: the client attached to this pane is asked for its pid
// and its TERM, and where that client is itself inside a tmux the next
// tmux out is asked the same about the pane the client runs in. The name
// is the TERM of the last client that answered, which is the terminal
// where the walk reached one and tmux-256color where it stopped inside a
// tmux, which names no terminal.
//
// Measured 2026-10-08, tmux 3.7c, kitty 0.48.2: kitty -> tmux -> tmux ->
// shell, the inner tmux's client answers tmux-256color, the outer's
// xterm-kitty, and a picture wrapped once per level draws.
//
// Empty where there is no socket to ask on, no pane to ask about, or no
// client attached — and then TERM, tmux's own, is still the best answer
// there is.
func behindTmux(ctx context.Context) string {
	key := muxKey()
	f := walk(ctx)
	walked.Lock()
	walked.key, walked.found = key, f
	walked.Unlock()
	return f.name
}

// walk is the climb behindTmux makes. A server that gives no answer at
// all ends it.
//
// A pane nobody named is found by its tty. TMUX_PANE is set in every pane
// tmux owns, but a shell that inherited TMUX and not it — a tmux run from
// a script, a login shell started by hand inside one — leaves the pane
// unknown, and the tty claude is on names it exactly: one pane owns one
// pty. A pane found by neither is a level with no pane, which pixel reads
// as a closed wire.
//
// The levels outside are found by the client's tty and nothing else. The
// server is the one the client was started inside (outerOf); the pane is
// the one on that server whose tty the client is on. An environment can
// carry a TMUX that is not in the way — a terminal started from a tmux
// pane hands its own shell that pane's TMUX — and the tty is what says the
// client is really inside it. A server with no pane on the client's tty is
// no level, and the client's TERM stands as the terminal's.
func walk(ctx context.Context) found {
	lv := Level{Socket: TmuxSocket(), Pane: TmuxPane()}
	if lv.Socket == "" {
		return found{}
	}
	if lv.Pane == "" {
		lv.Pane = paneOn(ctx, lv.Socket, claudeTTY())
	}
	f := found{levels: []Level{lv}}
	seen := map[string]bool{lv.Socket: true}
	for lv.Pane != "" {
		pid, n, err := clientOf(ctx, lv)
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			f.mute = map[string]error{lv.Socket: err}
		}
		if err != nil {
			break
		}
		if n != "" {
			f.name = n
		}
		if pid > 0 {
			f.client = pid
		}
		if pid <= 0 || len(f.levels) == maxLevels {
			break
		}
		sock := outerOf(pid)
		if sock == "" || seen[sock] {
			break
		}
		seen[sock] = true
		lv = Level{Socket: sock, Pane: paneOn(ctx, sock, ttyName(clientTTY(pid)))}
		if lv.Pane == "" {
			break
		}
		f.levels = append(f.levels, lv)
	}
	return f
}

// maxHops bounds the climb from a client to the shell that carries its
// TMUX: the client, the shell it was typed into, and a wrapper or two.
const maxHops = 8

// outerOf is the socket of the tmux a client runs inside, found by
// climbing from the client to its parents: the first that is a tmux server
// is the server, by the socket it listens on, and the first whose
// environment carries a TMUX names it there.
//
// Both, because neither is always there. The client's own TMUX is usually
// gone: tmux refuses to start inside a tmux until TMUX is unset, so a
// nested client is started as `TMUX= tmux` or after `unset TMUX`. The
// shell above it still has it, because /proc shows a process's
// environment as it was at exec and an unset does not reach that — but a
// client the shell exec'd has no shell above it, and its parent is the
// server itself. Measured 2026-10-08, tmux 3.7c: `unset TMUX; exec tmux
// -L in attach` in a pane of server out left the client with no TMUX and
// a parent whose comm is "tmux: server" and which listens on out's socket.
func outerOf(pid int) string {
	for hop := 0; hop < maxHops && pid > 1; hop++ {
		if procComm(pid) == "tmux: server" {
			return listening(pid)
		}
		env, ok := procEnv(pid)
		if !ok {
			return ""
		}
		if v := env["TMUX"]; v != "" {
			s, _, _ := strings.Cut(v, ",")
			return s
		}
		pid = procParent(pid)
	}
	return ""
}

// clientOf is the client attached to a pane, as tmux reports it: its pid,
// and its TERM. One question for both, so a walk that ends at the first
// level costs what naming the terminal always cost. Zero and empty where
// no client is attached — tmux then prints the separator alone. The error
// is a tmux that did not answer at all.
func clientOf(ctx context.Context, lv Level) (int, string, error) {
	out, err := askTmux(ctx, lv.Socket, "display-message", "-p", "-t", lv.Pane, "#{client_pid} #{client_termname}")
	if err != nil {
		return 0, "", err
	}
	p, n, ok := strings.Cut(out, " ")
	if !ok {
		return 0, "", nil
	}
	pid, err := strconv.Atoi(p)
	if err != nil || pid <= 0 {
		return 0, strings.TrimSpace(n), nil
	}
	return pid, strings.TrimSpace(n), nil
}

// ttyPath is a tty's name as tmux spells it in pane_tty: /dev/pts/7, or
// /dev/ttys003 on macOS. Anything else is refused rather than put into a
// format, because a comma or a brace in it would be tmux syntax and not a
// name.
var ttyPath = regexp.MustCompile(`^/dev/[A-Za-z0-9/]+$`)

// paneOn is the pane on this server whose tty is tty, or empty. The filter
// is tmux's own (list-panes -f, tmux 3.2 and later), so the answer is one
// pane id and not a list to be read back through a bound made for one.
// Measured on tmux 3.7c: `list-panes -a -f '#{==:#{pane_tty},/dev/pts/22}'
// -F '#{pane_id}'` answers %0 for the pane on that pty and nothing for a
// pty no pane owns. An older tmux refuses the flag and the pane stays
// unknown, which is where it was before this asked.
func paneOn(ctx context.Context, socket, tty string) string {
	if !ttyPath.MatchString(tty) {
		return ""
	}
	id, _ := askTmux(ctx, socket, "list-panes", "-a", "-f", "#{==:#{pane_tty},"+tty+"}", "-F", "#{pane_id}")
	if !paneID.MatchString(id) {
		return ""
	}
	return id
}

// paneID is one pane's id. Two panes on one pty would come back run
// together, and that is no pane to write to.
var paneID = regexp.MustCompile(`^%[0-9]+$`)

// ttyName is where a /proc fd link points: the device itself. A path that
// is not a link is already the device's name, which is what macOS's
// parentTTY gives.
func ttyName(p string) string {
	if l, err := os.Readlink(p); err == nil {
		return l
	}
	return p
}

// claudeTTY is the tty claude is on, by name: what its stdin links to. A
// variable so a law can put claude on a pty of its choosing.
var claudeTTY = func() string { return ttyName(parentTTY()) }

// procEnv is a process's environment as it was at exec: /proc on Linux,
// the kernel's argument area on macOS. A variable so a law can stand a
// client up. False where it cannot be read — another user's process, one
// gone — and the walk stops there, at the levels it has.
var procEnv = procEnvOf

// procParent is a process's parent, zero where it cannot be read. A
// variable for the same laws.
var procParent = procParentOf

// procComm is a process's command name, which a tmux server sets to
// "tmux: server". A variable for the same laws.
var procComm = procCommOf

// listening is the path of the unix socket a process listens on: the
// inodes of the sockets among its descriptors, matched in /proc/net/unix
// against the one entry that accepts connections (flags 00010000). That is
// the socket a tmux server is reached by. Empty where there is none, or it
// cannot be read.
var listening = func(pid int) string {
	dir := "/proc/" + strconv.Itoa(pid) + "/fd"
	fds, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	inodes := map[string]bool{}
	for _, fd := range fds {
		l, _ := os.Readlink(dir + "/" + fd.Name())
		if n, ok := strings.CutPrefix(l, "socket:["); ok {
			inodes[strings.TrimSuffix(n, "]")] = true
		}
	}
	b, err := os.ReadFile("/proc/net/unix")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		// Num RefCount Protocol Flags Type St Inode Path
		f := strings.Fields(line)
		if len(f) >= 8 && f[3] == "00010000" && inodes[f[6]] {
			return strings.Join(f[7:], " ")
		}
	}
	return ""
}

// clientTTY is the path whose link names a client's tty: the tmux client
// is on the pane's pty, so its stdin is that pane's tty. A variable for
// the same law.
var clientTTY = func(pid int) string { return "/proc/" + strconv.Itoa(pid) + "/fd/0" }
