// wall.go — box drawing, where no picture reaches.
//
// A picture reaches the screen as the module's Image, which Claude Code
// writes itself. Behind tmux or screen 2.1.293 drew none, and forced to,
// wrote it bare, which tmux eats into its status line (measured, tmux
// 3.7c). mosh drops the escape whoever writes it (term.Mosh). A background
// job's worker cannot see the tmux, screen or mosh its viewer is behind,
// and an unforced job draws no Image at all. Those are the wall, and
// elementForm is where it is decided.
//
// There a graph is box drawing, which every terminal draws with its own
// hand, and nowhere else: this is the one file that imports internal/cells,
// and scripts/check.sh holds it to that.

package drawer

import (
	"context"
	"fmt"

	"github.com/sureffi/drawer/internal/cells"
	"github.com/sureffi/drawer/internal/grid"
	"github.com/sureffi/drawer/internal/layout"
	"github.com/sureffi/drawer/internal/notice"
)

// glyphRows is the graph in box drawing, or a notice with the source under
// it — which the second answer says — or nil where not even a notice fits.
func glyphRows(ctx context.Context, src string, width int) (rows []string, isNotice bool) {
	g, err := layout.Read(ctx, src)
	if err == nil {
		if rows := cells.Draw(g, width, grid.MaxRows); rows != nil {
			return grid.TrimBlank(rows), false
		}
		err = fmt.Errorf("box drawing will not hold this in %d columns and %d rows", width, grid.MaxRows)
	}
	rows = noticeOver(notice.Reason(err), src, width)
	return rows, rows != nil
}
