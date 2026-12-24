package ui

import (
	"database/sql"
	"fmt"
	"os"
	"strings"

	"charm.land/bubbles/v2/table"
	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Result holds the final query when exiting UI.
type Result struct {
	Query string
}

// Model represents the UI application state.
type Model struct {
	db         *sql.DB
	mode       Mode
	table      table.Model
	queryInput textarea.Model
	queryLines int // query lines after wrapping
	styles     styles
	err        error
	width      int
	height     int
	tableNames []string
	warnings   []string

	// Table data state
	tableState *TableState

	// Result when exiting
	result *Result
}

// Result returns the final query result.
func (m Model) Result() *Result {
	return m.result
}

// NewModel creates a new UI model.
func NewModel(db *sql.DB, tableNames, warnings []string) Model {
	m := Model{
		db:         db,
		mode:       ModeQuery,
		table:      newTable(),
		queryInput: newQueryInput(tableNames),
		tableState: NewTableState(),
		tableNames: tableNames,
		warnings:   warnings,
	}
	// Dark until the terminal answers the background color query.
	m.applyStyles(true)
	return m
}

// applyStyles sets the styles of the model and its sub-components.
func (m *Model) applyStyles(isDark bool) {
	s := newStyles(isDark)
	m.styles = s

	ts := textarea.DefaultStyles(isDark)
	for _, state := range []*textarea.StyleState{&ts.Focused, &ts.Blurred} {
		state.Text = s.textBase
		state.CursorLine = s.textBase
		state.EndOfBuffer = lipgloss.NewStyle()
		state.Placeholder = styleTextMuted
	}
	ts.Blurred.Text = styleTextMuted
	ts.Blurred.CursorLine = ts.Blurred.Text
	ts.Cursor.Color = colorAccent
	m.queryInput.SetStyles(ts)

	tbl := table.DefaultStyles()
	// Gap on the right only, so the first column lines up with the query.
	tbl.Cell = s.textBase.Padding(0, columnGap, 0, 0)
	tbl.Header = tbl.Header.
		Padding(0, columnGap, 0, 0).
		BorderStyle(lipgloss.NormalBorder()).
		BorderForeground(colorMuted).
		Foreground(colorMuted).
		BorderBottom(true).
		Bold(false)
	tbl.Selected = lipgloss.NewStyle()
	m.table.SetStyles(tbl)
	m.syncTableView(false)
}

// newQueryInput creates a multiline query editor.
func newQueryInput(tableNames []string) textarea.Model {
	input := textarea.New()
	input.Placeholder = "SQL Query..."
	input.Prompt = ""
	input.ShowLineNumbers = false
	input.CharLimit = inputCharLimit
	input.SetWidth(inputInitialWidth)
	input.SetHeight(inputMaxHeight)
	input.KeyMap.InsertNewline.SetKeys("alt+enter")
	input.KeyMap.InsertNewline.SetHelp("alt+enter", "insert newline")

	if len(tableNames) > 0 {
		input.SetValue(fmt.Sprintf("SELECT * FROM %s LIMIT %d", tableNames[0], defaultQueryLimit))
	}

	input.Focus()
	return input
}

// refillQueryView scrolls the query editor back when rows below its last line are blank,
// as after deleting lines or enlarging the terminal. The editor scrolls only to follow
// the cursor, so the cursor goes to the start and back.
func (m *Model) refillQueryView() {
	row, col := m.queryInput.Line(), m.queryInput.Column()
	m.queryInput.MoveToBegin()
	for range m.queryLines {
		if m.queryInput.Line() == row {
			break
		}
		m.queryInput.CursorDown()
	}
	m.queryInput.SetCursorColumn(col)
	m.queryInput.SetHeight(m.queryInput.Height())
}

// countWrappedLines counts lines the way the query editor wraps them. The editor does not
// expose this number, so an editor that grows with its content is measured instead.
func countWrappedLines(text string, width int) int {
	ruler := textarea.New()
	ruler.Prompt = ""
	ruler.ShowLineNumbers = false
	ruler.CharLimit = 0
	ruler.MaxHeight = 0
	ruler.DynamicHeight = true
	ruler.SetWidth(width)
	ruler.SetValue(text)
	return ruler.Height()
}

// newTable creates a configured table component.
func newTable() table.Model {
	return table.New(
		table.WithColumns([]table.Column{{Title: "Results", Width: initialColumnWidth}}),
		table.WithRows([]table.Row{}),
		table.WithFocused(false),
		table.WithHeight(initialTableHeight),
	)
}

// initQueryMsg is sent to trigger initial query execution.
type initQueryMsg struct{}

// Init implements tea.Model.
func (m Model) Init() tea.Cmd {
	return tea.Batch(
		textarea.Blink,
		tea.RequestBackgroundColor,
		func() tea.Msg { return initQueryMsg{} },
	)
}

// Update implements tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case initQueryMsg:
		m.executeQuery()
	case tea.BackgroundColorMsg:
		m.applyStyles(msg.IsDark())
	case tea.WindowSizeMsg:
		m.handleWindowResize(msg)
	case tea.KeyPressMsg:
		if cmd, quit := m.handleKeyMsg(msg); quit {
			return m, tea.Quit
		} else if cmd != nil {
			cmds = append(cmds, cmd)
		}
	}

	cmds = append(cmds, m.updateComponents(msg)...)
	m.queryLines = countWrappedLines(m.queryInput.Value(), m.queryInput.Width())
	if m.queryInput.ScrollYOffset() > max(0, m.queryLines-m.queryInput.Height()) {
		m.refillQueryView()
	}

	return m, tea.Batch(cmds...)
}

// updateComponents updates sub-components and handles state changes.
func (m *Model) updateComponents(msg tea.Msg) []tea.Cmd {
	var cmds []tea.Cmd

	prevCursor := m.table.Cursor()

	m.table, _ = m.table.Update(msg)

	var cmd tea.Cmd
	m.queryInput, cmd = m.queryInput.Update(msg)
	cmds = append(cmds, cmd)

	// Update cell marker when row cursor changes (lightweight, preserves viewport)
	if m.mode == ModeTable && m.table.Cursor() != prevCursor {
		m.syncTableView(false)
	}

	return cmds
}

// handleWindowResize updates dimensions on window resize.
func (m *Model) handleWindowResize(msg tea.WindowSizeMsg) {
	m.width = msg.Width
	m.height = msg.Height
	// Fixed for a given terminal height, so that the table stays put while typing.
	inputHeight := max(1, min(inputMaxHeight, msg.Height/inputHeightRatio, msg.Height-chromeHeight-minTableHeight))
	m.queryInput.SetWidth(msg.Width - framePadding)
	m.queryInput.SetHeight(inputHeight)
	// A table without a width draws nothing, which would shrink its frame until the first result.
	m.table.SetWidth(max(1, msg.Width-framePadding))
	m.table.SetHeight(max(minTableHeight, msg.Height-chromeHeight-inputHeight))
	m.syncTableView(true)
}

// handleKeyMsg processes key events and returns a command and quit flag.
func (m *Model) handleKeyMsg(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	switch msg.String() {
	case "ctrl+c":
		return nil, true

	case "esc":
		query := m.queryInput.Value()
		if strings.TrimSpace(query) != "" {
			m.result = &Result{Query: query}
		}
		return nil, true

	case "enter":
		if m.mode == ModeQuery {
			m.executeQuery()
		}
		return nil, false

	case "tab":
		return m.toggleMode(), false

	default:
		if m.mode == ModeTable {
			m.handleTableNavigation(msg)
		}
	}
	return nil, false
}

// toggleMode switches between Query and Table modes.
func (m *Model) toggleMode() tea.Cmd {
	if m.mode == ModeQuery {
		m.mode = ModeTable
		m.queryInput.Blur()
		m.table.Focus()
		m.syncTableView(false)
		return nil
	}
	m.mode = ModeQuery
	m.table.Blur()
	m.syncTableView(false)
	return m.queryInput.Focus()
}

// handleTableNavigation handles column cursor movement in table mode.
func (m *Model) handleTableNavigation(msg tea.KeyPressMsg) {
	moveLeft := msg.String() == "left" || msg.String() == "h"
	moveRight := msg.String() == "right" || msg.String() == "l"

	var moved bool
	if moveLeft {
		moved = m.tableState.MoveLeft()
	} else if moveRight {
		moved = m.tableState.MoveRight()
	}

	if !moved {
		return
	}

	m.syncTableView(false)
}

// syncTableView updates the bubbles table with current state.
// rebuildColumns is needed when the set or width of the visible columns changes.
// It also resets the scroll position, as far as the cursor allows.
func (m *Model) syncTableView(rebuildColumns bool) {
	if len(m.tableState.Columns()) == 0 {
		return
	}

	visibleCols := m.visibleColumnCount()
	if m.tableState.AdjustOffset(visibleCols) {
		rebuildColumns = true
	}
	start, end := m.tableState.VisibleColumnRange(visibleCols)
	actualCols := end - start // actual number of columns to display
	colWidth := m.calculateColumnWidth(actualCols)
	cursor := m.table.Cursor()

	cols := m.tableState.BuildVisibleColumns(visibleCols, colWidth)
	m.stretchLastColumn(cols)
	for i := range cols {
		style := styleTextMuted
		if m.mode == ModeTable && i == m.tableState.ColCursor()-start {
			style = styleTextAccent
		}
		moreLeft := i == 0 && start > 0
		moreRight := i == len(cols)-1 && end < len(m.tableState.Columns())
		cols[i].Title = columnTitle(cols[i], style, moreLeft, moreRight)
	}
	if rebuildColumns {
		m.table.SetRows([]table.Row{})
		m.table.SetWidth((len(cols)-1)*(colWidth+columnGap) + cols[len(cols)-1].Width + columnGap)
	}
	m.table.SetColumns(cols)

	rows := m.tableState.BuildVisibleRows(cursor, visibleCols, m.table.Height(), m.cellMarker(), m.styles.textBase)
	m.table.SetRows(rows)

	if rebuildColumns {
		// Restore cursor by moving from top (SetCursor alone doesn't update viewport)
		m.table.GotoTop()
		for i := 0; i < cursor; i++ {
			m.table.MoveDown(1)
		}
	}
}

// stretchLastColumn gives the last column the width that is left over, so that the
// table ends at the frame's right edge. The frame cuts off the gap after it.
func (m *Model) stretchLastColumn(cols []table.Column) {
	last := &cols[len(cols)-1]
	if last.Width == maxColumnWidth {
		return
	}
	last.Width = max(last.Width, m.width-framePadding-(len(cols)-1)*(last.Width+columnGap))
}

// cellMarker returns the marker of the selected cell, styled for the current mode.
func (m Model) cellMarker() string {
	if m.mode == ModeTable {
		return styleTextAccent.Render(cellMarker)
	}
	return styleTextMuted.Render(cellMarker)
}

// columnTitle styles a title, with an accent arrow at the edge of the view while more columns follow.
func columnTitle(col table.Column, style lipgloss.Style, moreLeft, moreRight bool) string {
	title, width := col.Title, col.Width
	var left, right string
	if moreLeft {
		left = styleTextAccent.Render(moreLeftMark)
		title = strings.TrimPrefix(title, " ")
		width--
	}
	if moreRight {
		right = styleTextAccent.Render(moreRightMark)
		width--
		style = style.Width(width)
	}
	return left + style.Render(ansi.Truncate(title, width, "…")) + right
}

// visibleColumnCount returns the number of columns that can fit in the view.
func (m *Model) visibleColumnCount() int {
	if m.width == 0 {
		return maxVisibleCols
	}
	count := (m.width - framePadding) / (defaultColumnWidth + columnGap)
	if count < 1 {
		return 1
	}
	if count > maxVisibleCols {
		return maxVisibleCols
	}
	return count
}

// calculateColumnWidth returns the optimal column width based on terminal width.
func (m *Model) calculateColumnWidth(numCols int) int {
	if m.width == 0 || numCols == 0 {
		return defaultColumnWidth
	}
	available := m.width - framePadding - (numCols * columnGap)
	width := available / numCols
	if width < minColumnWidth {
		return minColumnWidth
	}
	if width > maxColumnWidth {
		return maxColumnWidth
	}
	return width
}

// Run starts the UI application and returns the final query if any.
func Run(db *sql.DB, tableNames, warnings []string) (*Result, error) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return nil, fmt.Errorf("failed to open /dev/tty: %w", err)
	}
	defer func() { _ = tty.Close() }()

	p := tea.NewProgram(
		NewModel(db, tableNames, warnings),
		tea.WithInput(tty),
		tea.WithOutput(tty),
	)

	m, err := p.Run()
	if err != nil {
		return nil, err
	}

	if model, ok := m.(Model); ok {
		return model.result, nil
	}

	return nil, nil
}

// executeQuery runs the current query and updates the table.
func (m *Model) executeQuery() {
	query := m.queryInput.Value()
	if strings.TrimSpace(query) == "" {
		return
	}

	rows, err := m.db.Query(query)
	if err != nil {
		m.err = err
		return
	}
	defer func() { _ = rows.Close() }()

	cols, tableRows, err := SQLRowsToTableData(rows)
	if err != nil {
		m.err = err
		return
	}

	m.tableState.SetData(cols, tableRows)
	m.syncTableView(true)
	// SetCursor clamps to the rows already in the table, so it must follow the sync.
	m.table.SetCursor(0)
	m.syncTableView(false)
	m.err = nil
}
