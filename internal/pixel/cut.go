// cut.go — the block of cells a picture stands in, and the picture painted
// for exactly that block.
//
// The cut is arithmetic on a laid-out drawing: the columns its width takes
// at the cell's own type, fewer where the window or a ceiling says so, and
// the rows that follow. Every ceiling is met by drawing smaller, never by
// not drawing. kitty and ghostty fit a PNG into its U=1 block keeping its
// aspect and centring it, measured on kitty 0.48.2 and ghostty 1.3.1, so a
// smaller picture, or one cut for a cell the terminal did not name, is the
// whole picture in type of another size than the text around it.
//
// The ceilings are Claude Code's Image element's on 2.1.293, 1..255 cells
// and 1..4096 pixels on either axis and a PNG of at most 2 MiB, which is what
// the picture goes out through. What is left to refuse is a block under four
// columns, a deadline already spent, and a source graphviz will not lay
// out.

package pixel

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/goccy/go-graphviz/cgraph"
	"github.com/sureffi/drawer/internal/layout"
	"github.com/sureffi/drawer/internal/term"
	"github.com/sureffi/drawer/internal/theme"
)

// MaxRows and MaxCols bound a picture's block: Claude Code's Image takes
// 1..255 cells on either axis. MaxRows is not grid.MaxRows: that is the box drawing's
// ceiling, where 120 rows of strokes is already a wall, and a picture taller
// than this at its width is drawn smaller instead.
const (
	MaxRows = 255
	MaxCols = 255
)

// MaxSide is the most pixels a picture is on either side. Claude Code's
// Image refuses past it, read from the 2.1.293 binary: "source.png
// declares WxH pixels; a side is 1 to 4096", and a refused Image is the
// whole message's ui.render tree dropped for Claude Code's own drawing,
// every fence in it as source (measured, claude plugin test). kitty
// 0.48.2 and ghostty 1.3.1 hold more, 10000 a side (measured 2026-10-08).
// At most 205 rows of a 20 px cell, 94 of a 44 px one.
const MaxSide = 4096

// MaxPNG is the most a picture weighs, in bytes of PNG: Claude Code's Image
// refuses a heavier one. Measured, a 120-node graph cut 255 columns wide
// for a 20x44 cell is 138x93 cells, 2760x4084 px, held by MaxSide, and
// 2068732 bytes in full colour, a hair under; for a 9x20 cell it is
// 255x191 cells and 1580052 bytes.
const MaxPNG = 2 << 20

// minCols is the narrowest block that is a picture of anything.
const minCols = 4

// AssumedCell is the cell a picture is cut for where the terminal named no
// size in pixels: a background job's pty, measured, and any pty whose far
// side passes the bytes and not the pixel size. It is kitty's stock cell,
// 9x20, measured on the rig. The guess only sizes the type: the terminal
// fits the picture into its block whatever cell it was painted for.
var AssumedCell = term.Geom{CellW: 9, CellH: 20}

// Picture is one drawn picture: enough to draw it again at the same cut.
// The orientation is part of the cut — empty as written, top-down where
// it was flipped to fit the width.
// Geom is the cell it was cut for, AssumedCell where the terminal named
// none, for the same reason: the type was set for that cell. Tag is the
// fence's label where the picture is an svg's (svg.go), and empty for a
// graph's.
type Picture struct {
	Src     string         `json:"src"`
	Cols    int            `json:"cols"`
	Rows    int            `json:"rows"`
	Geom    term.Geom      `json:"geom"`
	Rankdir cgraph.RankDir `json:"rankdir,omitempty"`
	Tag     string         `json:"tag,omitempty"`
}

// Cut is the picture for a block of cells: the cut — its columns up
// to the width, the rows that follow, and the orientation it was laid out
// in — and the pixels painted for exactly that block. The picture is
// cut to whole columns so kitty scales nothing on the axis that has to
// line up with text.
//
// Two layouts, as the box drawing tries: as written, and top-down, because
// rows scroll where columns run out. As written wins outright when it
// fits at the cell's own type, and is the only layout made. Otherwise
// each is squeezed into the width and under MaxRows, and the one that
// keeps more of its type is the picture, as written on a tie. Measured, a
// 38-node graph written left-to-right at 169 columns keeps 0.54 of its
// type in 18 rows; top-down it keeps 0.97 in 56.
//
// A picture heavier than MaxPNG is cut again, fewer columns, until it is
// not. The weight goes with the area, so each cut takes the square root of
// the overshoot off the columns.
func Cut(ctx context.Context, th *theme.Theme, src string, width int, geom term.Geom) ([]byte, Picture, error) {
	d, p, zoom, err := cut(ctx, th, src, width, geom)
	if err != nil {
		return nil, Picture{}, err
	}
	return lighten(ctx, d, th.Face(), p, zoom, MaxPNG)
}

// lighten paints the cut, and cuts it again fewer columns for as long as
// the PNG weighs more than ceiling.
func lighten(ctx context.Context, d *layout.Drawing, face string, p Picture, zoom float64, ceiling int) ([]byte, Picture, error) {
	for {
		png, err := paintPNG(ctx, d, face, zoom, ceiling)
		if err != nil {
			return nil, Picture{}, err
		}
		if len(png) <= ceiling {
			return png, p, nil
		}
		cols := min(p.Cols-1, int(float64(p.Cols)*math.Sqrt(float64(ceiling)/float64(len(png)))))
		z, rows, err := pixelZoom(d, cols, p.Geom)
		if err != nil {
			return nil, Picture{}, err
		}
		p.Cols, p.Rows, zoom = cols, rows, z
	}
}

// cut is the choosing half of Cut: the layout it settled on, the block of
// cells it will stand in, and the zoom that puts it there. Nothing is
// painted, so what the cut chose can be read — by the caller above, and by
// a law — without decoding a picture to find out.
func cut(ctx context.Context, th *theme.Theme, src string, width int, geom term.Geom) (*layout.Drawing, Picture, float64, error) {
	if !geom.OK() {
		geom = AssumedCell
	}
	width = min(width, MaxCols)
	if width < minCols {
		return nil, Picture{}, 0, fmt.Errorf("%d columns is too narrow for a picture; it takes %d", width, minCols)
	}
	var best *layout.Drawing
	cols, rows, zoom := 0, 0, 0.0
	rd := cgraph.RankDir("")
	var last error
	for _, try := range layout.Orientations(src) {
		d, err := RenderThemed(ctx, th, src, FontPt(geom.CellW), try)
		if err != nil {
			return nil, Picture{}, 0, err
		}
		c, z, r, err := fitCols(d, width, geom)
		if err != nil {
			last = err
			continue
		}
		if best == nil || z > zoom {
			best, cols, rows, zoom, rd = d, c, r, z, try
		}
		if try == "" && z >= 1 {
			break
		}
	}
	if best == nil {
		return nil, Picture{}, 0, last
	}
	return best, Picture{Src: src, Cols: cols, Rows: rows, Geom: geom, Rankdir: rd}, zoom, nil
}

// fitCols is the block a laid-out picture takes: the columns its width
// takes at the cell's own type, no more than the width, no more than keep
// it MaxRows tall and MaxSide pixels each way, and no fewer than minCols.
// Each ceiling is a zoom, and the columns are the whole ones under the
// lowest; a row or a pixel the rounding puts back over is a column less.
func fitCols(d *layout.Drawing, width int, geom term.Geom) (int, float64, int, error) {
	b := canvas(d)
	pxW, pxH := b.w()*pxPerPt, b.h()*pxPerPt
	if pxW <= 0 || pxH <= 0 {
		return 0, 0, 0, errors.New("the picture has no size")
	}
	cw := float64(geom.CellW)
	cols := max(int(math.Ceil(pxW/cw)), minCols)
	tall := float64(min(MaxRows*geom.CellH, MaxSide))
	ceiling := math.Min(tall/pxH*pxW, MaxSide) / cw
	cols = min(cols, width, int(math.Min(ceiling, MaxCols)))
	var err error
	for ; cols >= minCols; cols-- {
		var z float64
		var r int
		if z, r, err = pixelZoom(d, cols, geom); err == nil {
			return cols, z, r, nil
		}
	}
	if err == nil {
		err = fmt.Errorf("too tall for a picture: under %d columns at %d rows and %d px a side", minCols, MaxRows, MaxSide)
	}
	return 0, 0, 0, err
}

// pixelZoom is the cut's arithmetic: the zoom that puts a laid-out
// picture's width on exactly `cols` columns, and the rows that follow. The
// rows are those of the height paint paints at that zoom, rounded as paint
// rounds it: a height a hair over a whole number of cells is painted on
// that number, and a row more would be a block the picture does not fill.
// An error is a block that will not do — under minCols, over MaxCols, over
// MaxRows, or a side over MaxSide as paint will size it.
func pixelZoom(d *layout.Drawing, cols int, geom term.Geom) (float64, int, error) {
	if cols < minCols {
		return 0, 0, errors.New("too narrow to draw")
	}
	if cols > MaxCols {
		return 0, 0, fmt.Errorf("%d columns; the ceiling is %d", cols, MaxCols)
	}
	if !geom.OK() {
		geom = AssumedCell
	}
	b := canvas(d)
	pxW, pxH := b.w()*pxPerPt, b.h()*pxPerPt
	if pxW <= 0 || pxH <= 0 {
		return 0, 0, errors.New("the picture has no size")
	}
	zoom := min(float64(cols*geom.CellW)/pxW, maxZoom)
	w, h := math.Round(b.w()*(zoom*pxPerPt)), math.Round(b.h()*(zoom*pxPerPt))
	rows := int(math.Ceil(h / float64(geom.CellH)))
	if rows < 1 || rows > MaxRows {
		return 0, 0, fmt.Errorf("%d rows; the ceiling is %d", rows, MaxRows)
	}
	if w > MaxSide || h > MaxSide {
		return 0, 0, fmt.Errorf("%.0fx%.0f px; the ceiling is %d a side", w, h, MaxSide)
	}
	return zoom, rows, nil
}
