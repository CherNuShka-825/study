// Package ui contains the terminal UI. It communicates only through the session API.
package ui

import (
	"fmt"
	"strconv"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/discovery"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/game"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/session"
)

const (
	formFields     = 6
	maxInputChars  = 128
	defaultWidth   = 80
	defaultHeight  = 24
	minViewport    = 1
	maxCatalogRows = 12
)

type screen uint8

const (
	menu screen = iota
	catalog
	create
	remote
)

type Controller interface {
	Commands() chan<- session.Command
	Snapshots() <-chan session.Snapshot
}

type snapshotMsg session.Snapshot
type closedMsg struct{}
type Model struct {
	controller                                  Controller
	snapshot                                    session.Snapshot
	screen                                      screen
	inputs                                      []textinput.Model
	focus, selection, width, height, panX, panY int
	viewing                                     bool
	quitting                                    bool
	notice                                      string
}

var titleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("42"))
var mutedStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
var warningStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("214"))
var errorStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("196"))
var selectedStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("81"))
var snakeColors = []string{"42", "81", "214", "141", "203", "226"}

func New(c Controller) Model {
	m := Model{controller: c, width: defaultWidth, height: defaultHeight, inputs: make([]textinput.Model, formFields)}
	cfg := game.DefaultConfig()
	defaults := []string{"player", "snake", strconv.Itoa(cfg.Width), strconv.Itoa(cfg.Height), strconv.Itoa(cfg.Food), strconv.FormatInt(cfg.Delay.Milliseconds(), 10)}
	for i := range m.inputs {
		m.inputs[i] = textinput.New()
		m.inputs[i].SetValue(defaults[i])
		m.inputs[i].CharLimit = maxInputChars
	}
	return m
}

func (m Model) waitSnapshot() tea.Cmd {
	return func() tea.Msg {
		v, ok := <-m.controller.Snapshots()
		if !ok {
			return closedMsg{}
		}
		return snapshotMsg(v)
	}
}

func (m Model) Init() tea.Cmd { return m.waitSnapshot() }

func (m *Model) send(c session.Command) bool {
	select {
	case m.controller.Commands() <- c:
		m.notice = ""
		return true
	default:
		m.notice = fmt.Sprintf("Command queue is full (capacity %d); try again", session.CommandCapacity)
		return false
	}
}

func (m *Model) focusField(i int) tea.Cmd {
	for j := range m.inputs {
		m.inputs[j].Blur()
	}
	m.focus = i
	return m.inputs[i].Focus()
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case closedMsg:
		return m, tea.Quit
	case snapshotMsg:
		old := m.snapshot.Mode
		var selectedKey discovery.Key
		if m.selection >= 0 && m.selection < len(m.snapshot.Games) {
			selectedKey = m.snapshot.Games[m.selection].Key
		}
		m.snapshot = session.Snapshot(v)
		for i, e := range m.snapshot.Games {
			if e.Key == selectedKey {
				m.selection = i
				break
			}
		}
		if m.selection >= len(m.snapshot.Games) {
			m.selection = max(0, len(m.snapshot.Games)-1)
		}
		if old != session.Menu && m.snapshot.Mode == session.Menu {
			m.screen = menu
			m.panX = 0
			m.panY = 0
			if m.quitting {
				return m, tea.Quit
			}
		}
		return m, m.waitSnapshot()
	case tea.WindowSizeMsg:
		m.width = v.Width
		m.height = v.Height
		return m, nil
	case tea.KeyPressMsg:
		k := v.String()
		m.notice = ""
		if k == "ctrl+c" {
			if m.snapshot.Mode == session.Menu {
				return m, tea.Quit
			}
			m.quitting = m.send(session.Command{Kind: session.Leave})
			return m, nil
		}
		switch m.snapshot.Mode {
		case session.Connecting, session.Recovering:
			if k == "esc" {
				m.send(session.Command{Kind: session.Cancel})
			}
			return m, nil
		case session.Leaving:
			return m, nil
		case session.Playing:
			return m.updateGame(k)
		case session.Menu:
			return m.updateMenu(v, k)
		}
	}
	if m.snapshot.Mode == session.Menu && m.screen != menu && m.screen != catalog {
		var cmd tea.Cmd
		m.inputs[m.focus], cmd = m.inputs[m.focus].Update(msg)
		return m, cmd
	}
	if m.snapshot.Mode == session.Menu && m.screen == catalog && m.focus == 0 {
		var cmd tea.Cmd
		m.inputs[0], cmd = m.inputs[0].Update(msg)
		return m, cmd
	}
	return m, nil
}
