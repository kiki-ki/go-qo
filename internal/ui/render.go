package ui

import (
	"fmt"
	"math"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// View renders the UI display.
func (m Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	return v
}

func (m Model) render() string {
	info := m.renderTableList()
	if m.mode == ModeTable {
		info = m.renderCellDetail()
	}
	query := lipgloss.JoinVertical(lipgloss.Left, m.queryInput.View(), m.renderMessage())
	result := lipgloss.JoinVertical(lipgloss.Left, m.table.View(), "", info)

	return lipgloss.JoinVertical(lipgloss.Left,
		m.renderFrame(ModeQuery, query, m.queryThumb(), ""),
		m.renderFrame(ModeTable, result, m.tableThumb(), m.positionLabel()),
		m.renderFooter(),
	)
}

// renderFrame draws the frame of a mode, in the accent color while that mode is active.
// The right border doubles as a scrollbar. The borders hold the mode name and label.
func (m Model) renderFrame(mode Mode, content string, thumb scrollThumb, label string) string {
	borderColor, titleStyle := colorMuted, styleTextMuted
	if m.mode == mode {
		borderColor, titleStyle = colorAccent, styleTextAccent.Bold(true)
	}
	border := lipgloss.RoundedBorder()
	frame := lipgloss.NewStyle().
		Border(border, false, false, false, true).
		BorderForeground(borderColor).
		Padding(0, 1)
	if m.width >= frameMinWidth {
		content = lipgloss.NewStyle().MaxWidth(m.width - framePadding).Render(content)
		frame = frame.Width(m.width - 1)
	}
	left := frame.Render(content)

	var right []string
	for row := range lipgloss.Height(left) {
		if row >= thumb.start && row < thumb.start+thumb.size {
			right = append(right, scrollThumbMark)
		} else {
			right = append(right, border.Right)
		}
	}

	line := lipgloss.Width(left) - 1
	borderStyle := lipgloss.NewStyle().Foreground(borderColor)
	title := " " + string(mode) + " "
	top := borderStyle.Render(border.TopLeft+border.Top) + titleStyle.Render(title) +
		borderStyle.Render(strings.Repeat(border.Top, max(0, line-lipgloss.Width(title)-1))+border.TopRight)

	end := border.BottomRight
	if label != "" && lipgloss.Width(label)+3 <= line {
		line -= lipgloss.Width(label) + 3
		end = " " + styleTextMuted.Render(label) + " " + borderStyle.Render(border.Bottom+border.BottomRight)
	} else {
		end = borderStyle.Render(end)
	}
	bottom := borderStyle.Render(border.BottomLeft+strings.Repeat(border.Bottom, line)) + end
	return lipgloss.JoinVertical(lipgloss.Left,
		top,
		lipgloss.JoinHorizontal(lipgloss.Top, left, borderStyle.Render(strings.Join(right, "\n"))),
		bottom,
	)
}

// positionLabel tells how many rows there are, and which one is selected in table mode.
// Columns are included only while some of them are off screen.
func (m Model) positionLabel() string {
	row, totalRows, col, totalCols := m.tableState.Position(max(0, m.table.Cursor()))
	if totalCols == 0 {
		return ""
	}
	rows, cols := fmt.Sprintf("%d rows", totalRows), fmt.Sprintf("%d cols", totalCols)
	if m.mode == ModeTable && totalRows > 0 {
		rows, cols = fmt.Sprintf("%d/%s", row, rows), fmt.Sprintf("%d/%s", col, cols)
	}
	if totalCols > m.visibleColumnCount() {
		return cols + ", " + rows
	}
	return rows
}

// scrollThumb is the part of a frame's right border that marks the visible rows.
type scrollThumb struct {
	start, size int
}

// newScrollThumb places a thumb on a track of visible rows. It is empty when all rows fit.
// It touches an end of the track only when the view is scrolled all the way there,
// unless the track is too short to leave a gap at both ends.
func newScrollThumb(visible, total, offset int) scrollThumb {
	hidden := total - visible
	if visible <= 0 || hidden <= 0 {
		return scrollThumb{}
	}
	size := max(1, visible*visible/total)
	end := visible - size
	start := int(math.Round(float64(offset) / float64(hidden) * float64(end)))
	if offset > 0 && offset < hidden && end >= 2 {
		start = min(max(start, 1), end-1)
	}
	return scrollThumb{start: start, size: size}
}

func (m Model) queryThumb() scrollThumb {
	return newScrollThumb(m.queryInput.Height(), m.queryLines, m.queryInput.ScrollYOffset())
}

func (m Model) tableThumb() scrollThumb {
	thumb := newScrollThumb(m.table.Height(), len(m.tableState.Rows()), m.tableOffset())
	thumb.start += tableHeaderHeight
	return thumb
}

// tableOffset returns how many rows are scrolled past. The table does not expose
// it, so it is derived from the line where the selected row is drawn.
func (m Model) tableOffset() int {
	lines := strings.Split(m.table.View(), "\n")
	for i, line := range lines[min(tableHeaderHeight, len(lines)):] {
		if strings.Contains(line, m.cellMarker()) {
			return max(0, m.table.Cursor()-i)
		}
	}
	return 0
}

// renderFooter builds the line below the frames with the key hints.
func (m Model) renderFooter() string {
	hints := make([]string, 0, len(m.mode.Commands()))
	for _, cmd := range m.mode.Commands() {
		hints = append(hints, m.styles.textBase.Render(cmd.key)+" "+styleTextMuted.Render(cmd.message))
	}
	// Line up with the content inside the frames.
	footer := strings.Repeat(" ", framePadding/2) + strings.Join(hints, "   ")
	if m.width > 0 {
		footer = lipgloss.NewStyle().MaxWidth(m.width).Render(footer)
	}
	return footer
}

// renderCellDetail returns the full content of the selected cell.
func (m Model) renderCellDetail() string {
	colName, value, ok := m.tableState.SelectedCell(max(0, m.table.Cursor()))
	if !ok {
		return m.styles.textBase.Render("(no data)")
	}
	name := colName + ": "
	if m.width > 0 {
		value = ansi.Truncate(value, max(cellDetailMinWidth, m.width-framePadding-lipgloss.Width(name)), "…")
	}
	return styleTextAccent.Render(name) + m.styles.textBase.Render(value)
}

// renderMessage returns the error, or the load warnings while there is no error.
// Always returns one line to prevent layout shift.
func (m Model) renderMessage() string {
	var message string
	switch {
	case m.err != nil:
		message = strings.ReplaceAll(fmt.Sprintf("Error: %v", m.err), "\n", " ")
	case len(m.warnings) > 0:
		// Stays on screen because a query for a renamed column's original name
		// silently returns the column that kept that name.
		message = "Warning: " + strings.Join(m.warnings, "; ")
	}
	if width := m.width - framePadding; width > 0 {
		message = ansi.Truncate(message, width, "…")
	}
	return styleTextError.Render(message)
}

// renderTableList returns the list of available tables.
func (m Model) renderTableList() string {
	if len(m.tableNames) == 0 {
		return ""
	}
	return styleTextMuted.Render("Tables: ") + m.styles.textBase.Render(strings.Join(m.tableNames, ", "))
}
