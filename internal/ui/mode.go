package ui

import "slices"

type Mode string

const (
	ModeQuery Mode = "QUERY"
	ModeTable Mode = "TABLE"
)

func (m Mode) Commands() []modeCommand {
	switch m {
	case ModeQuery:
		return queryModeCommands
	case ModeTable:
		return tableModeCommands
	default:
		return baseModeCommands
	}
}

var (
	baseModeCommands = []modeCommand{
		{key: "Tab", message: "mode"},
		{key: "Esc", message: "output"},
	}
	queryModeCommands = slices.Concat(baseModeCommands, []modeCommand{
		{key: "Enter", message: "run"},
		{key: "Alt+Enter", message: "newline"},
	})
	tableModeCommands = slices.Concat(baseModeCommands, []modeCommand{
		{key: "jk/hl", message: "move"},
	})
)

type modeCommand struct {
	key     string
	message string
}
