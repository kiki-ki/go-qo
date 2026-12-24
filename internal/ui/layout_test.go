package ui_test

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/kiki-ki/go-qo/internal/ui"
)

var ansiPattern = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// plainView returns the view without styling.
func plainView(m tea.Model) string {
	return ansiPattern.ReplaceAllString(m.(ui.Model).View().Content, "")
}

func pressKeys(m tea.Model, keys ...tea.KeyPressMsg) tea.Model {
	for _, key := range keys {
		m, _ = m.Update(key)
	}
	return m
}

// newWideModel returns a model showing 50 rows of 8 columns in an 80x24 terminal.
func newWideModel(t *testing.T) tea.Model {
	t.Helper()
	const query = "WITH RECURSIVE n(a) AS (SELECT 1 UNION ALL SELECT a+1 FROM n WHERE a < 50) " +
		"SELECT a, a AS b, a AS c, a AS d, a AS e, a AS f, a AS g, a AS h FROM n"
	m, _ := ui.NewModel(setupTestTable(t), nil, nil).Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m, _ = m.Update(tea.PasteMsg{Content: query})
	return pressKeys(m, tea.KeyPressMsg{Code: tea.KeyEnter})
}

// linesWith returns the indexes of the lines that contain text.
func linesWith(view, text string) []int {
	var found []int
	for i, line := range strings.Split(view, "\n") {
		if strings.Contains(line, text) {
			found = append(found, i)
		}
	}
	return found
}

func TestLayout_FitsTerminal(t *testing.T) {
	db := setupTestTable(t)
	for _, width := range []int{24, 40, 80, 200} {
		for _, height := range []int{12, 13, 14, 18, 24, 67} {
			t.Run(fmt.Sprintf("%dx%d", width, height), func(t *testing.T) {
				var m tea.Model = ui.NewModel(db, []string{"test", strings.Repeat("long_table_name", 20)}, nil)
				m, _ = m.Update(tea.WindowSizeMsg{Width: width, Height: height})
				m, _ = m.Update(tea.PasteMsg{Content: strings.Repeat(" very long line", 20) + "\n\n\n\n\n\n\n"})
				m = pressKeys(m, tea.KeyPressMsg{Code: tea.KeyEnter})
				for _, mode := range []string{"query", "table"} {
					view := plainView(m)
					if w, h := lipgloss.Width(view), lipgloss.Height(view); w != width || h != height {
						t.Errorf("%s mode draws %dx%d", mode, w, h)
					}
					m = pressKeys(m, tea.KeyPressMsg{Code: tea.KeyTab})
				}
			})
		}
	}
}

func TestLayout_TableStaysPutWhileTyping(t *testing.T) {
	m, _ := ui.NewModel(setupTestTable(t), []string{"test"}, nil).Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = pressKeys(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	before := linesWith(plainView(m), "Alice")
	if len(before) != 1 {
		t.Fatalf("expected one result line with Alice, got %v", before)
	}

	newline := tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt}
	m = pressKeys(m, slices.Repeat([]tea.KeyPressMsg{newline}, 8)...)
	if after := linesWith(plainView(m), "Alice"); !slices.Equal(before, after) {
		t.Errorf("results moved from line %v to %v", before, after)
	}

	m = pressKeys(m, tea.KeyPressMsg{Text: "invalid"}, tea.KeyPressMsg{Code: tea.KeyEnter})
	if after := linesWith(plainView(m), "Alice"); !slices.Equal(before, after) {
		t.Errorf("an error moved the results from line %v to %v", before, after)
	}

	// SQLite repeats the unterminated text in the error, line break included.
	m = pressKeys(m, slices.Repeat([]tea.KeyPressMsg{{Code: tea.KeyBackspace}}, 100)...)
	m, _ = m.Update(tea.PasteMsg{Content: "SELECT 'abc\ndef"})
	m = pressKeys(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if after := linesWith(plainView(m), "Alice"); !slices.Equal(before, after) {
		t.Errorf("a multiline error moved the results from line %v to %v:\n%s", before, after, plainView(m))
	}
}

func TestLayout_QueryScrollbar(t *testing.T) {
	const thumb = "▌"
	m, _ := ui.NewModel(setupTestTable(t), nil, nil).Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m, _ = m.Update(tea.PasteMsg{Content: "1\n2\n3\n4"})
	if got := linesWith(plainView(m), thumb); got != nil {
		t.Errorf("scrollbar shown on lines %v although the query fits", got)
	}

	m, _ = m.Update(tea.PasteMsg{Content: "\n5\n6\n7\n8"})
	if got := linesWith(plainView(m), thumb); !slices.Equal(got, []int{3, 4}) {
		t.Errorf("at the end of the query the thumb is on lines %v, want 3 and 4", got)
	}

	up := tea.KeyPressMsg{Code: tea.KeyUp}
	m = pressKeys(m, slices.Repeat([]tea.KeyPressMsg{up}, 7)...)
	if got := linesWith(plainView(m), thumb); !slices.Equal(got, []int{1, 2}) {
		t.Errorf("at the start of the query the thumb is on lines %v, want 1 and 2", got)
	}
}

func TestLayout_QueryScrollbarCountsWrappedLines(t *testing.T) {
	m, _ := ui.NewModel(setupTestTable(t), nil, nil).Update(tea.WindowSizeMsg{Width: 44, Height: 24})
	// Two words do not fit on a line, so each one gets its own.
	m, _ = m.Update(tea.PasteMsg{Content: strings.TrimSpace(strings.Repeat(strings.Repeat("w", 22)+" ", 6))})
	m = pressKeys(m, slices.Repeat([]tea.KeyPressMsg{{Code: tea.KeyUp}}, 6)...)
	if got := linesWith(plainView(m), "▌"); len(got) == 0 || got[0] != 1 {
		t.Errorf("want a thumb at the top while wrapped lines are hidden, got lines %v:\n%s", got, plainView(m))
	}
}

func TestLayout_TableScrollbar(t *testing.T) {
	const thumb = "▌"
	down := tea.KeyPressMsg{Text: "j", Code: 'j'}
	m := pressKeys(newWideModel(t), tea.KeyPressMsg{Code: tea.KeyTab})
	header := linesWith(plainView(m), "│ ─")[0]
	top := linesWith(plainView(m), thumb)
	if len(top) == 0 || top[0] != header+1 {
		t.Fatalf("thumb should start on the first row, got lines %v", top)
	}
	m = pressKeys(m, down, down, down)
	if got := linesWith(plainView(m), thumb); !slices.Equal(got, top) {
		t.Errorf("thumb moved from %v to %v although the view did not scroll", top, got)
	}

	m = pressKeys(m, slices.Repeat([]tea.KeyPressMsg{down}, 22)...)
	middle := linesWith(plainView(m), thumb)
	if len(middle) == 0 || middle[0] <= top[0] {
		t.Errorf("thumb should leave the first row after scrolling, got lines %v", middle)
	}
	m = pressKeys(m, tea.KeyPressMsg{Code: tea.KeyTab})
	if got := linesWith(plainView(m), thumb); !slices.Equal(got, middle) {
		t.Errorf("switching modes moved the thumb from %v to %v", middle, got)
	}
	m = pressKeys(m, tea.KeyPressMsg{Code: tea.KeyTab})

	m = pressKeys(m, slices.Repeat([]tea.KeyPressMsg{down}, 24)...)
	last := linesWith(plainView(m), "▶")
	if got := linesWith(plainView(m), thumb); len(got) == 0 || !slices.Equal(got[len(got)-1:], last) {
		t.Errorf("thumb should end on the last row %v, got lines %v", last, got)
	}
	for _, i := range last {
		// Rows above the cursor keep the space for the marker.
		if line := strings.Split(plainView(m), "\n")[i-1]; !strings.HasPrefix(line, "│   49 ") {
			t.Errorf("row above the last one is not aligned: %q", line)
		}
	}
	if view := plainView(m); !strings.Contains(view, "50/50 rows") {
		t.Errorf("expected the last row to be selected, got:\n%s", view)
	}
}

func TestLayout_MarksColumnsOffScreen(t *testing.T) {
	m := newWideModel(t)
	if view := plainView(m); !strings.Contains(view, "8 cols, 50 rows") {
		t.Errorf("expected the column count while columns are off screen, got:\n%s", view)
	}

	m = pressKeys(m, tea.KeyPressMsg{Code: tea.KeyTab})
	right := tea.KeyPressMsg{Text: "l", Code: 'l'}
	for _, step := range []struct {
		moves       int
		left, right bool
		position    string
	}{{0, false, true, "1/8 cols"}, {5, true, true, "6/8 cols"}, {2, true, false, "8/8 cols"}} {
		m = pressKeys(m, slices.Repeat([]tea.KeyPressMsg{right}, step.moves)...)
		view := plainView(m)
		if strings.Contains(view, "‹") != step.left || strings.Contains(view, "›") != step.right {
			t.Errorf("after %d more moves want left=%v right=%v, got:\n%s", step.moves, step.left, step.right, view)
		}
		if step.right && !strings.Contains(view, "› │\n") {
			t.Errorf("the right arrow should be at the frame's edge, got:\n%s", view)
		}
		if !strings.Contains(view, step.position) {
			t.Errorf("want position %s, got:\n%s", step.position, view)
		}
	}
}

func TestLayout_WideningShowsHiddenColumnsAgain(t *testing.T) {
	m, _ := ui.NewModel(setupTestTable(t), []string{"test"}, nil).Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = pressKeys(m, tea.KeyPressMsg{Code: tea.KeyEnter}, tea.KeyPressMsg{Code: tea.KeyTab}, tea.KeyPressMsg{Code: tea.KeyRight})
	want := plainView(m)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 24, Height: 24})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if got := plainView(m); got != want {
		t.Errorf("view changed after narrowing and widening, got:\n%s\nwant:\n%s", got, want)
	}
}

func TestLayout_LongColumnNameEndsWithEllipsis(t *testing.T) {
	m, _ := ui.NewModel(setupTestTable(t), nil, nil).Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m, _ = m.Update(tea.PasteMsg{Content: "SELECT 1 AS customer_shipping_address_line_one, 2, 3, 4, 5"})
	m = pressKeys(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if view := plainView(m); !regexp.MustCompile(`customer_\w*…`).MatchString(view) {
		t.Errorf("shortened column name has no ellipsis:\n%s", view)
	}
}

func TestLayout_Screens(t *testing.T) {
	m, _ := ui.NewModel(setupTestTable(t), []string{"test"}, nil).Update(tea.WindowSizeMsg{Width: 60, Height: 14})
	m = pressKeys(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m, _ = m.Update(tea.PasteMsg{Content: "SELECT *\nFROM test"})
	m = pressKeys(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	query := plainView(m)
	table := plainView(pressKeys(m, tea.KeyPressMsg{Code: tea.KeyTab}, tea.KeyPressMsg{Code: tea.KeyRight}))
	failed := plainView(pressKeys(m, tea.KeyPressMsg{Text: "s"}, tea.KeyPressMsg{Code: tea.KeyEnter}))

	for _, screen := range []struct{ name, got, want string }{
		{"query", query, `
╭─ QUERY ──────────────────────────────────────────────────╮
│ SELECT *                                                 │
│ FROM test                                                │
│                                                          │
╰──────────────────────────────────────────────────────────╯
╭─ TABLE ──────────────────────────────────────────────────╮
│   id                          name                       │
│ ──────────────────────────────────────────────────────── │
│ ▶ 1                           Alice                      │
│   2                           Bob                        │
│                                                          │
│ Tables: test                                             │
╰───────────────────────────────────────────────── 2 rows ─╯
  Tab mode   Esc output   Enter run   Alt+Enter newline`},
		{"table", table, `
╭─ QUERY ──────────────────────────────────────────────────╮
│ SELECT *                                                 │
│ FROM test                                                │
│                                                          │
╰──────────────────────────────────────────────────────────╯
╭─ TABLE ──────────────────────────────────────────────────╮
│   id                          name                       │
│ ──────────────────────────────────────────────────────── │
│   1                         ▶ Alice                      │
│   2                           Bob                        │
│                                                          │
│ name: Alice                                              │
╰─────────────────────────────────────────────── 1/2 rows ─╯
  Tab mode   Esc output   jk/hl move`},
		{"error", failed, `
╭─ QUERY ──────────────────────────────────────────────────╮
│ SELECT *                                                 │
│ FROM tests                                               │
│ Error: SQL logic error: no such table: tests (1)         │
╰──────────────────────────────────────────────────────────╯
╭─ TABLE ──────────────────────────────────────────────────╮
│   id                          name                       │
│ ──────────────────────────────────────────────────────── │
│ ▶ 1                           Alice                      │
│   2                           Bob                        │
│                                                          │
│ Tables: test                                             │
╰───────────────────────────────────────────────── 2 rows ─╯
  Tab mode   Esc output   Enter run   Alt+Enter newline`},
	} {
		// The footer is padded with spaces to the frame width.
		if got := strings.TrimRight(screen.got, " "); got != strings.TrimPrefix(screen.want, "\n") {
			t.Errorf("%s screen:\n%s\nwant:%s", screen.name, got, screen.want)
		}
	}
}

func TestLayout_AccentMarksActiveFrame(t *testing.T) {
	const accent, muted = "\x1b[95m", "\x1b[38;5;244m"
	corners := regexp.MustCompile(`(\x1b\[[0-9;]*m)╭`)
	frames := func(m tea.Model) []string {
		var colors []string
		for _, match := range corners.FindAllStringSubmatch(m.(ui.Model).View().Content, -1) {
			colors = append(colors, match[1])
		}
		return colors
	}

	m := newWideModel(t)
	if got := frames(m); !slices.Equal(got, []string{accent, muted}) {
		t.Errorf("query mode frame colors: %q", got)
	}
	if !strings.Contains(m.(ui.Model).View().Content, accent+"›") {
		t.Error("the arrow for hidden columns should be in the accent color")
	}
	m = pressKeys(m, tea.KeyPressMsg{Code: tea.KeyTab})
	if got := frames(m); !slices.Equal(got, []string{muted, accent}) {
		t.Errorf("table mode frame colors: %q", got)
	}
}

func TestLayout_AccentMarksActivePosition(t *testing.T) {
	const accent = "\x1b[95m"
	marks := func(m tea.Model) []bool {
		view := m.(ui.Model).View().Content
		return []bool{
			strings.Contains(view, accent+"▶"),
			regexp.MustCompile(`\x1b\[(1;95|95;1)m TABLE `).MatchString(view),
			regexp.MustCompile(`\x1b\[95m[^\x1b]*\bf\b`).MatchString(view), // the selected column
		}
	}

	right := tea.KeyPressMsg{Text: "l", Code: 'l'}
	m := pressKeys(newWideModel(t), tea.KeyPressMsg{Code: tea.KeyTab})
	if !regexp.MustCompile(`\x1b\[95m +a\b`).MatchString(m.(ui.Model).View().Content) {
		t.Error("the selected column should be accented right after switching to table mode")
	}
	m = pressKeys(m, right, right, right, right, right)
	if got := marks(m); slices.Contains(got, false) {
		t.Errorf("table mode should accent the marker, frame name and column, got %v", got)
	}
	if !strings.Contains(m.(ui.Model).View().Content, accent+"‹") {
		t.Error("the arrow for hidden columns should be in the accent color")
	}
	m = pressKeys(m, tea.KeyPressMsg{Code: tea.KeyTab})
	if got := marks(m); slices.Contains(got, true) {
		t.Errorf("query mode should not accent anything about the cell, got %v", got)
	}
}

func TestLayout_ArrowKeepsColumnAligned(t *testing.T) {
	right := tea.KeyPressMsg{Text: "l", Code: 'l'}
	m := pressKeys(newWideModel(t), tea.KeyPressMsg{Code: tea.KeyTab}, right, right, right, right, right, right, right)
	lines := strings.Split(plainView(m), "\n")
	header := lines[linesWith(plainView(m), "‹")[0]]
	row := lines[linesWith(plainView(m), "▶")[0]]
	column := func(line, text string) int {
		return lipgloss.Width(line[:strings.Index(line, text)])
	}
	if h, r := column(header, "e"), column(row, "1"); h != r {
		t.Errorf("first column name starts at %d but its value at %d:\n%s\n%s", h, r, header, row)
	}
}

func TestLayout_QueryViewStaysFull(t *testing.T) {
	newQuery := func(height int) tea.Model {
		m, _ := ui.NewModel(setupTestTable(t), nil, nil).Update(tea.WindowSizeMsg{Width: 40, Height: height})
		m, _ = m.Update(tea.PasteMsg{Content: "l1\nl2\nl3\nl4\nl5\nl6\nl7\nl8"})
		return m
	}
	check := func(name string, m tea.Model, first, last string) {
		t.Helper()
		view := plainView(m)
		if !slices.Equal(linesWith(view, first), []int{1}) || !slices.Equal(linesWith(view, last), []int{4}) {
			t.Errorf("%s: want %s to %s on the 4 editor rows, got:\n%s", name, first, last, view)
		}
		if got := linesWith(view, "▌"); len(got) == 0 || got[len(got)-1] != 4 {
			t.Errorf("%s: thumb should end on the last editor row, got lines %v", name, got)
		}
	}

	backspace := tea.KeyPressMsg{Code: tea.KeyBackspace}
	check("after deleting lines", pressKeys(newQuery(24), slices.Repeat([]tea.KeyPressMsg{backspace}, 6)...), "l3", "l6")

	taller, _ := newQuery(12).Update(tea.WindowSizeMsg{Width: 40, Height: 24})
	check("after enlarging", taller, "l5", "l8")
	taller = pressKeys(taller, tea.KeyPressMsg{Text: "X"}, tea.KeyPressMsg{Code: tea.KeyEscape})
	if got := taller.(ui.Model).Result().Query; !strings.HasSuffix(got, "l8X") {
		t.Errorf("the cursor moved, query is now %q", got)
	}
}

func TestLayout_LineBreaksInColumnName(t *testing.T) {
	m, _ := ui.NewModel(setupTestTable(t), nil, nil).Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	m, _ = m.Update(tea.PasteMsg{Content: "SELECT count(\n*\n) FROM test"})
	m = pressKeys(m, tea.KeyPressMsg{Code: tea.KeyEnter}, tea.KeyPressMsg{Code: tea.KeyTab})
	view := plainView(m)
	if got := len(linesWith(view, "count( * )")); got != 2 {
		t.Errorf("want the name once in the header and once in the detail, got %d", got)
	}
	if h := lipgloss.Height(view); h != 20 {
		t.Errorf("view is %d rows high, want 20:\n%s", h, view)
	}
}

func TestLayout_WideTextEndsWithEllipsis(t *testing.T) {
	m, _ := ui.NewModel(setupTestTable(t), nil, nil).Update(tea.WindowSizeMsg{Width: 60, Height: 20})
	long := strings.Repeat("日本語", 20)
	m, _ = m.Update(tea.PasteMsg{Content: "SELECT '" + long + "' AS v"})
	m = pressKeys(m, tea.KeyPressMsg{Code: tea.KeyEnter}, tea.KeyPressMsg{Code: tea.KeyTab})
	if view := plainView(m); !regexp.MustCompile(`v: \S+…`).MatchString(view) {
		t.Errorf("shortened value has no ellipsis:\n%s", view)
	}

	m = pressKeys(m, tea.KeyPressMsg{Code: tea.KeyTab}, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m, _ = m.Update(tea.PasteMsg{Content: "SELECT " + long})
	m = pressKeys(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if view := plainView(m); !regexp.MustCompile(`Error: .*…`).MatchString(view) {
		t.Errorf("shortened error has no ellipsis:\n%s", view)
	}
}

func TestLayout_KeepsSpacesInColumnName(t *testing.T) {
	m, _ := ui.NewModel(setupTestTable(t), nil, nil).Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	m, _ = m.Update(tea.PasteMsg{Content: `SELECT 1 AS "first  name"`})
	m = pressKeys(m, tea.KeyPressMsg{Code: tea.KeyEnter}, tea.KeyPressMsg{Code: tea.KeyTab})
	if view := plainView(m); !strings.Contains(view, "first  name: 1") {
		t.Errorf("column name changed:\n%s", view)
	}
}

func TestLayout_ErrorIsRed(t *testing.T) {
	m, _ := ui.NewModel(setupTestTable(t), nil, nil).Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	m = pressKeys(m, tea.KeyPressMsg{Text: "invalid"}, tea.KeyPressMsg{Code: tea.KeyEnter})
	if view := m.(ui.Model).View().Content; !strings.Contains(view, "\x1b[91mError: ") {
		t.Error("the error should be red")
	}
}

func TestLayout_ValuesStandOutFromLabels(t *testing.T) {
	const muted = "\x1b[38;5;244m"
	for _, tc := range []struct {
		background, base string
	}{{"#000000", "\x1b[97m"}, {"#ffffff", "\x1b[30m"}} {
		m, _ := ui.NewModel(setupTestTable(t), []string{"test"}, nil).Update(tea.WindowSizeMsg{Width: 80, Height: 20})
		m = pressKeys(m, tea.KeyPressMsg{Code: tea.KeyEnter})
		m, _ = m.Update(tea.BackgroundColorMsg{Color: lipgloss.Color(tc.background)})
		contains := func(want string) {
			t.Helper()
			if view := m.(ui.Model).View().Content; !regexp.MustCompile(want).MatchString(view) {
				t.Errorf("on %s: no match for %q in:\n%q", tc.background, want, view)
			}
		}

		base, gray := regexp.QuoteMeta(tc.base), regexp.QuoteMeta(muted)
		contains(gray + "▶\\x1b\\[m" + base + " 1") // the selected cell
		contains(base + "  Alice")
		contains(gray + "  name")
		contains(gray + " TABLE ")
		contains(gray + "Tables: ")
		contains(gray + "mode")

		m = pressKeys(m, tea.KeyPressMsg{Code: tea.KeyTab})
		contains(gray + "SELECT")
		contains("\x1b\\[95m▶\\x1b\\[m" + base + " 1")
	}
}
