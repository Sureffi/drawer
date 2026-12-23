package pixel

import (
	"bytes"
	"image/png"
	"strings"
	"testing"

	"github.com/sureffi/drawer/internal/term"
)

// An SVG is cut so medium type is one glyph a cell: a picture is its
// width over cssGlyph in columns, fewer where the window is narrower, and
// painted at exactly those columns.
func TestAnSVGIsCutToItsType(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	src := `<svg xmlns="http://www.w3.org/2000/svg" width="480" height="96"><rect width="480" height="96" fill="#264"/></svg>`
	geom := term.Geom{CellW: 10, CellH: 20}
	for _, c := range []struct{ width, cols, rows int }{{100, 50, 5}, {20, 20, 2}} {
		b, p, err := CutSVG(t.Context(), nil, src, c.width, geom)
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		if p.Cols != c.cols || p.Rows != c.rows || cfg.Width != c.cols*geom.CellW || p.Tag != TagSVG {
			t.Errorf("width %d: %dx%d cells, %d px, tag %q", c.width, p.Cols, p.Rows, cfg.Width, p.Tag)
		}
	}
	if _, _, err := CutSVG(t.Context(), nil, "<svg><rect", 100, geom); err == nil || !strings.HasPrefix(err.Error(), "the SVG could not be read") {
		t.Errorf("a broken SVG said %v", err)
	}
}
