package ui_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/kiki-ki/go-qo/internal/ui"
)

func TestModel_PastePreservesQueryNewlines(t *testing.T) {
	const query = "SELECT id, name\n  FROM sample\n ORDER BY id"
	model := ui.NewModel(nil, nil, nil)
	updated, _ := model.Update(tea.WindowSizeMsg{Width: 90, Height: 24})
	updated, _ = updated.Update(tea.PasteMsg{Content: query})

	// Changing focus must not discard text or flatten the editor.
	updated, _ = updated.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	updated, _ = updated.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	updated, _ = updated.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	result := updated.(ui.Model).Result()
	if result == nil || result.Query != query {
		t.Fatalf("got %#v, want query %q", result, query)
	}

	var lines int
	for _, line := range strings.Split(updated.View().Content, "\n") {
		if strings.Contains(line, "SELECT id, name") || strings.Contains(line, "FROM sample") || strings.Contains(line, "ORDER BY id") {
			lines++
		}
	}
	if lines != 3 {
		t.Errorf("want query text on three visible lines, found %d", lines)
	}
}

func TestModel_AltEnterAddsLineWithoutRunningQuery(t *testing.T) {
	model := ui.NewModel(nil, nil, nil)
	updated, _ := model.Update(tea.KeyPressMsg{Text: "SELECT name"})
	updated, _ = updated.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt})
	updated, _ = updated.Update(tea.KeyPressMsg{Text: "  FROM sample"})
	updated, _ = updated.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

	const query = "SELECT name\n  FROM sample"
	result := updated.(ui.Model).Result()
	if result == nil || result.Query != query {
		t.Fatalf("got %#v, want query %q", result, query)
	}
	if view := updated.View().Content; !strings.Contains(view, "Enter: run") || !strings.Contains(view, "Alt+Enter: newline") {
		t.Errorf("expected run shortcut in query view")
	}
}

func TestModel_RunShortcutIgnoresBlankQueryAndTableMode(t *testing.T) {
	model := ui.NewModel(nil, nil, nil)
	updated, _ := model.Update(tea.PasteMsg{Content: " \n  "})
	updated, _ = updated.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	updated, _ = updated.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if updated.(ui.Model).Result() != nil {
		t.Fatal("blank query must not be sent to output")
	}

	model = ui.NewModel(nil, nil, nil)
	updated, _ = model.Update(tea.PasteMsg{Content: "SELECT name\n  FROM sample"})
	updated, _ = updated.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	updated, _ = updated.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if updated.(ui.Model).Result() != nil {
		t.Fatal("table mode must ignore the run shortcut")
	}
	updated, _ = updated.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt})
	updated, _ = updated.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if result := updated.(ui.Model).Result(); result == nil || result.Query != "SELECT name\n  FROM sample" {
		t.Errorf("table mode changed the query: got %#v", result)
	}
}

func TestModel_CtrlRDoesNotRunQuery(t *testing.T) {
	model := ui.NewModel(nil, nil, nil)
	updated, _ := model.Update(tea.PasteMsg{Content: "SELECT 1"})
	updated, _ = updated.Update(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	updated, _ = updated.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if result := updated.(ui.Model).Result(); result == nil || result.Query != "SELECT 1" {
		t.Errorf("Ctrl+R changed the query: got %#v", result)
	}
}
