package drawer

// The oracle for the hook wire. Not a golden file: the laws below are
// checked against the input the fixture carries, so a fixture cannot vouch for
// whatever the code happens to do today.
//
// Four laws, and they are the ones that would actually hurt:
//
//  1. Prose is not ours. Strip every fence from the input and from what
//     was displayed, and the remainder must be byte-identical. That
//     catches a lost delta, a doubled one, reordering, and any damage to
//     a sentence that merely mentions a fence.
//  2. A fence is replaced or returned, never eaten. Each fence in the
//     input maps in order to exactly one fence in the output, and that
//     output is either the same bytes or the drawn block for the same
//     source.
//  3. The block is well formed: a text fence that fits its width with a
//     drawing in it, or the notice that says why not with the source
//     under it, and no fence marker on any row between its own two.
//     checkDrawn is that law.
//  4. Where the deltas fell is not the reader's business. The whole input
//     handed over as one final delta displays the same bytes as the
//     stream did. That catches a fence closed in the wrong place, which
//     the other three can miss when the misplaced text comes back intact.

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/sureffi/drawer/internal/fence"
	"github.com/sureffi/drawer/internal/grid"
	"github.com/sureffi/drawer/internal/pixel"
)

// runDeltas replays a recorded delta stream through the transducer and
// checks what a reader would have seen against the text CC handed us.
//
//	drawer -deltas testdata/deltas-split-a.jsonl -size 100x40
func (r run) runDeltas(ctx context.Context, path string, w int) int {
	f, err := os.Open(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "-deltas:", err)
		return 1
	}
	defer f.Close()

	emit := func(src string, indent int) []string { return r.drawBlock(ctx, src, w-indent) }
	var in, shown strings.Builder
	var st fence.State
	// A recording is in the order the hook processes wrote it, which is the
	// order Claude Code started them and not the order of the deltas —
	// testdata/deltas-race.jsonl has the second before the first. The hook
	// takes its turn by index, so the transducer sees a message's deltas in
	// index order, and the replay does the same.
	var deltas []hookIn
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 1<<20)
	line := 0
	for sc.Scan() {
		raw := strings.TrimSpace(sc.Text())
		line++
		if raw == "" {
			continue
		}
		var p hookIn
		if err := json.Unmarshal([]byte(raw), &p); err != nil {
			fmt.Fprintf(os.Stderr, "-deltas: %s:%d: %v\n", path, line, err)
			return 1
		}
		deltas = append(deltas, p)
	}
	first := map[string]int{}
	for i, p := range deltas {
		if _, ok := first[p.MessageID]; !ok {
			first[p.MessageID] = i
		}
	}
	sort.SliceStable(deltas, func(i, j int) bool {
		a, b := deltas[i], deltas[j]
		if a.MessageID != b.MessageID {
			return first[a.MessageID] < first[b.MessageID]
		}
		return a.Index < b.Index
	})
	for _, p := range deltas {
		in.WriteString(p.Delta)
		shown.WriteString(fence.Stream(ctx, p.Delta, p.Final, &st, emit))
	}
	if st.InFence {
		fmt.Fprintf(os.Stderr, "-deltas: %s: stream ended with a fence still held — "+
			"its text was suppressed and never given back\n", path)
		return 1
	}

	var whole fence.State
	if one := fence.Stream(ctx, in.String(), true, &whole, emit); one != shown.String() {
		fmt.Fprintf(os.Stderr, "-deltas: %s: the display depends on where the deltas fell\n", path)
		fmt.Fprintf(os.Stderr, "  in one delta: %q\n", clip(one))
		fmt.Fprintf(os.Stderr, "  as streamed:  %q\n", clip(shown.String()))
		return 1
	}

	srcFences, srcProse := splitFences(in.String())
	outFences, outProse := splitFences(shown.String())

	if srcProse != outProse {
		fmt.Fprintf(os.Stderr, "-deltas: %s: prose outside fences was altered\n", path)
		fmt.Fprintf(os.Stderr, "  handed to us: %q\n", clip(srcProse))
		fmt.Fprintf(os.Stderr, "  displayed:    %q\n", clip(outProse))
		return 1
	}
	if len(srcFences) != len(outFences) {
		fmt.Fprintf(os.Stderr, "-deltas: %s: %d fences in, %d out\n",
			path, len(srcFences), len(outFences))
		return 1
	}

	drawn := 0
	for i, sf := range srcFences {
		of := outFences[i]
		if sf == of {
			continue // returned untouched: the honest failure
		}
		f, _ := fence.OpenerOf(strings.SplitN(sf, "\n", 2)[0])
		if err := checkDrawn(of, fence.Body(sf, f), w); err != nil {
			fmt.Fprintf(os.Stderr, "-deltas: %s: fence %d: %v\n", path, i+1, err)
			return 1
		}
		drawn++
	}
	fmt.Printf("%d fences, %d replaced, %d returned whole\n",
		len(srcFences), drawn, len(srcFences)-drawn)
	return 0
}

// splitFences pulls every fence out of text — as the transducer reads
// one, whatever it is labelled, so a fence quoted inside another is the
// content it is — and returns them in order alongside the text that
// remains, each block replaced by one NUL so the prose comparison stays
// positional.
func splitFences(text string) ([]string, string) {
	var fences []string
	var prose strings.Builder
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		f, ok := fence.OpenerOf(lines[i])
		end := -1
		if ok {
			for j := i + 1; j < len(lines); j++ {
				if f.Closes(lines[j]) {
					end = j
					break
				}
			}
		}
		if end < 0 {
			prose.WriteString(lines[i])
			prose.WriteString("\n")
			continue
		}
		fences = append(fences, strings.Join(lines[i:end+1], "\n"))
		prose.WriteString("\x00\n")
		i = end
	}
	return fences, prose.String()
}

// checkDrawn is law 3: the fence is text's, every row fits the width it was
// drawn for, no row inside it is a fence marker — the stray of a fence the
// transducer closed in the wrong place — and something was actually drawn:
// a line, a placeholder, or the notice that says why not, with the source
// under it.
func checkDrawn(block, src string, w int) error {
	lines := strings.Split(block, "\n")
	if len(lines) < 3 || strings.TrimSpace(lines[0]) != fenceOpen ||
		strings.TrimSpace(lines[len(lines)-1]) != fenceTick {
		return fmt.Errorf("drawn block is not a text fence")
	}
	body := lines[1 : len(lines)-1]
	drawn := false
	for _, row := range body {
		plain := grid.StripSGR(row)
		if _, ok := fence.OpenerOf(plain); ok {
			return fmt.Errorf("a fence marker inside the drawn block: %q", plain)
		}
		if n := grid.Cells(plain); n > w {
			return fmt.Errorf("row is %d cells in %d columns: %q", n, w, plain)
		}
		if strings.ContainsAny(plain, "─│╭╮╰╯▶◀▲▼") || strings.ContainsRune(plain, pixel.PlaceholderRune) ||
			strings.Contains(plain, "no diagram") {
			drawn = true
		}
	}
	if !drawn {
		return fmt.Errorf("fence was replaced and nothing was drawn in its place")
	}
	if strings.Contains(block, "no diagram") && !strings.Contains(block, strings.TrimSpace(strings.Split(src, "\n")[0])) {
		return fmt.Errorf("a notice without the source it is about")
	}
	return nil
}

func clip(s string) string {
	if len(s) > 120 {
		return s[:120] + "…"
	}
	return s
}
