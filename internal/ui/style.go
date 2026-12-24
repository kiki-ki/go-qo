package ui

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
)

// cellMarker is the character used to indicate the selected cell.
const cellMarker = "▶"

const (
	moreLeftMark  = "‹"
	moreRightMark = "›"
)

const scrollThumbMark = "▌"

var cellGutter = strings.Repeat(" ", lipgloss.Width(cellMarker+" "))

// Color palette.
// Reference: https://www.ditig.com/256-colors-cheat-sheet
var (
	colorError  = lipgloss.Color("9")  // red
	colorAccent = lipgloss.Color("13") // pink
	// A fixed gray, because some themes set ANSI bright black to the background color.
	colorMuted = lipgloss.Color("244")
)

var (
	styleTextMuted  = lipgloss.NewStyle().Foreground(colorMuted)
	styleTextAccent = lipgloss.NewStyle().Foreground(colorAccent)
	styleTextError  = lipgloss.NewStyle().Foreground(colorError)
)

// styles holds the styles that depend on the terminal background.
type styles struct {
	colorBase color.Color
	textBase  lipgloss.Style
}

func newStyles(isDark bool) styles {
	base := lipgloss.LightDark(isDark)(lipgloss.Color("0"), lipgloss.Color("15")) // black/white
	return styles{
		colorBase: base,
		textBase:  lipgloss.NewStyle().Foreground(base),
	}
}

// Table column dimensions.
const (
	defaultColumnWidth = 15
	minColumnWidth     = 10
	maxColumnWidth     = 200
	maxVisibleCols     = 5 // max columns to display at once
	columnGap          = 2
)

// Layout offsets for terminal dimensions.
const (
	framePadding      = 4
	frameMinWidth     = 20
	frameBorderHeight = 2
	messageHeight     = 1
	tableInfoHeight   = 2
	footerHeight      = 1
	chromeHeight      = 2*frameBorderHeight + messageHeight + tableInfoHeight + footerHeight
	tableHeaderHeight = 2
	minTableHeight    = tableHeaderHeight + 1
)

// Input component settings.
const (
	inputCharLimit          = 1000 // max characters in query input
	inputInitialWidth       = 100  // initial width before window resize
	inputMaxHeight          = 4
	terminalRowsPerInputRow = 6
)

// Initial table settings (before data is loaded).
const (
	initialTableHeight = 10
	initialColumnWidth = 20
	defaultQueryLimit  = 10 // LIMIT value for default query
)

// Cell detail display settings.
const (
	cellDetailMinWidth = 20 // minimum width for cell value display
)
