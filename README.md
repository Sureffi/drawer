# drawer

[![check](https://github.com/sureffi/drawer/actions/workflows/check.yml/badge.svg)](https://github.com/sureffi/drawer/actions/workflows/check.yml)

Claude draws. Ask anything with a shape in it and the picture is in the
reply, where the words are, while it's still typing. How your services
hang together, the fork in a decision, a screen before it's built: a grid
with the cursor on a row, the same grid in three tints, and you say which.
No tab, no file, no browser. It's in the terminal, in the conversation,
and it scrolls past like any other line.

Under it: Claude writes Graphviz or SVG, drawer renders it in place. One
binary, kitty or ghostty, two lines to install.

The model drawing while it thinks:

![a live session](demo/session.gif)

A screen mocked up in the reply:

![a screen mocked up in the reply](demo/mock/take.gif)

## install

    /plugin marketplace add sureffi/drawer
    /plugin install drawer@drawer

Then ask for a graph. Nothing else is installed: graphviz, resvg and the
type are in the binary.

drawer is for kitty and ghostty; in other terminals a picture is empty boxes.

Pictures take Claude Code's theme; `DRAWER_THEME` names a theme file.

## developing

    git clone https://github.com/sureffi/drawer && cd drawer
    scripts/check.sh
    claude --plugin-dir /path/to/drawer

## license

MIT; NOTICE names what the binary embeds and its licences.
