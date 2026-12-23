package drawer

import (
	"strings"
	"testing"

	"github.com/sureffi/drawer/internal/pixel"
)

// In a window an svg is a picture.
func TestAnSVGIsAPictureInAWindow(t *testing.T) {
	src := `<svg xmlns="http://www.w3.org/2000/svg" width="200" height="40"><rect width="200" height="40" fill="#264"/></svg>`
	if el := pictureAt(t).elementOf(t.Context(), pixel.TagSVG, src, 100); el.Kind != "image" {
		t.Errorf("a window drew %s", el.Kind)
	}
}

// SVG has no box drawing. Behind the wall an svg is a notice saying so,
// over its source.
func TestAnSVGBehindTheWallIsANotice(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	src := "<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"20\" height=\"20\"/>"
	for _, at := range []place{{tty: true, tmux: true}, {tty: true, screen: true}} {
		el := (run{at: at, theme: &inForce{}}).elementOf(t.Context(), pixel.TagSVG, src, 80)
		if said := textIn(el); el.Kind != "text" || !el.Notice || !strings.Contains(said, "svg has no box drawing") || !strings.Contains(said, src) {
			t.Errorf("%+v: %+v", at, el)
		}
	}
}
