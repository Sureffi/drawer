// drawer — a ```dot fence in Claude Code becomes a drawing, in place.
//
// One binary, nothing else running. The plugin's hooks module
// (hooks/render.tsx) is asked by Claude Code about each fence as it streams
// and each message once it is whole, and runs this binary for the drawing:
// graphviz compiled in, no `dot` on the PATH, and the answer a picture for
// Claude Code to place, which kitty and ghostty draw. Where no picture can
// reach the screen it is box drawing. The plugin in this repo is how it is
// installed; scripts/drawer is what finds and execs it.
//
//	drawer -element              # what the hooks module runs: one fence on stdin, its drawing as JSON
//	drawer -rail                 # the paint of a list's rail: the theme's user-message background
//	drawer -list                 # what the hooks module runs: one list block on stdin, its rows as JSON
//	drawer -context              # what a model should know, for a SessionStart hook to hand it
//	drawer -show-theme           # the theme in force, as DOT: a theme file starts here
//	drawer -dot FILE -png OUT    # the picture, to a file
//	drawer -doctor               # what this terminal gets, and why
//	drawer -version              # the release this binary was built from
package main

import (
	"os"

	"github.com/sureffi/drawer/internal/drawer"
)

func main() { os.Exit(drawer.Main(os.Args[1:])) }
