package ui

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/cheat"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/game"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/session"
)

func (m Model) updateGame(k string) (tea.Model, tea.Cmd) {
	p := m.snapshot.State.Players[m.snapshot.ID]
	switch k {
	case "f1":
		m.send(session.Command{Kind: session.ToggleCheat, Cheat: cheat.AntiDeath})
	case "f2":
		m.send(session.Command{Kind: session.ToggleCheat, Cheat: cheat.Autopilot})
	case "q", "esc":
		m.send(session.Command{Kind: session.Leave})
	case "v":
		status := game.Viewing
		if p.Status == game.Viewing {
			status = game.Playing
		}
		m.send(session.Command{Kind: session.Status, Status: status})
	case "r":
		m.send(session.Command{Kind: session.Invite})
	case "w", "up", "a", "left", "s", "down", "d", "right":
		var d game.Direction
		switch k {
		case "w", "up":
			d = game.Up
		case "a", "left":
			d = game.Left
		case "s", "down":
			d = game.Down
		case "d", "right":
			d = game.Right
		}
		if p.Status == game.Playing {
			m.send(session.Command{Kind: session.Steer, Direction: d})
		} else {
			delta := d.Delta()
			m.panX = max(0, min(m.snapshot.Config.Width-1, m.panX+delta.X))
			m.panY = max(0, min(m.snapshot.Config.Height-1, m.panY+delta.Y))
		}
	}
	return m, nil
}

func (m Model) updateMenu(msg tea.KeyPressMsg, k string) (tea.Model, tea.Cmd) {
	switch m.screen {
	case menu:
		switch k {
		case "q", "esc":
			return m, tea.Quit
		case "1":
			m.screen = create
			return m, m.focusField(0)
		case "2":
			if !m.send(session.Command{Kind: session.BrowseCatalog}) {
				return m, nil
			}
			m.screen = catalog
			m.viewing = false
			return m, m.focusField(0)
		case "3":
			m.screen = remote
			return m, m.focusField(0)
		}
	case catalog:
		switch k {
		case "esc":
			if !m.send(session.Command{Kind: session.HideCatalog}) {
				return m, nil
			}
			m.screen = menu
			m.inputs[0].Blur()
			return m, nil
		case "tab":
			if m.focus == 0 {
				m.inputs[0].Blur()
				m.focus = 1
			} else {
				return m, m.focusField(0)
			}
			return m, nil
		case "up":
			m.selection = max(0, m.selection-1)
			return m, nil
		case "down":
			m.selection = min(max(0, len(m.snapshot.Games)-1), m.selection+1)
			return m, nil
		case "enter":
			if len(m.snapshot.Games) > 0 && m.selection >= 0 && m.selection < len(m.snapshot.Games) {
				e := m.snapshot.Games[m.selection]
				status := game.Playing
				if m.viewing {
					status = game.Viewing
				}
				m.send(session.Command{Kind: session.Join, Key: e.Key, Player: m.inputs[0].Value(), Status: status})
			}
			return m, nil
		case "ctrl+v":
			m.viewing = !m.viewing
			return m, nil
		}
		if m.focus == 0 {
			var cmd tea.Cmd
			m.inputs[0], cmd = m.inputs[0].Update(msg)
			return m, cmd
		}
		if k == "v" {
			m.viewing = !m.viewing
		}
	case create, remote:
		count := formFields
		if m.screen == remote {
			count = 2
		}
		switch k {
		case "esc":
			m.screen = menu
			m.inputs[m.focus].Blur()
			return m, nil
		case "tab", "down":
			return m, m.focusField((m.focus + 1) % count)
		case "shift+tab", "up":
			return m, m.focusField((m.focus + count - 1) % count)
		case "enter":
			m.submit()
			return m, nil
		}
		var cmd tea.Cmd
		m.inputs[m.focus], cmd = m.inputs[m.focus].Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m *Model) submit() {
	c := session.Command{Kind: session.Create, Name: m.inputs[1].Value(), Player: m.inputs[0].Value()}
	var err error
	err = errors.Join(err, game.ValidateName(c.Player, "player name", game.MaxPlayerName), game.ValidateName(c.Name, "game name", game.MaxGameName))
	if m.screen == remote {
		if err != nil {
			m.notice = err.Error()
			return
		}
		c.Kind = session.CreateRemote
		m.send(c)
		return
	}
	fields := []struct {
		name     string
		min, max int
	}{
		{"width", game.MinSize, game.MaxSize},
		{"height", game.MinSize, game.MaxSize},
		{"static food", game.MinFood, game.MaxFood},
		{"tick interval (ms)", int(game.MinDelay / time.Millisecond), int(game.MaxDelay / time.Millisecond)},
	}
	values := make([]int, len(fields))
	for i, field := range fields {
		n, e := strconv.Atoi(m.inputs[i+2].Value())
		if e != nil {
			err = errors.Join(err, fmt.Errorf("%s must be an integer between %d and %d", field.name, field.min, field.max))
			continue
		}
		err = errors.Join(err, game.ValidateRange(field.name, n, field.min, field.max))
		values[i] = n
	}
	if err != nil {
		m.notice = err.Error()
		return
	}
	c.Config = game.Config{Width: values[0], Height: values[1], Food: values[2], Delay: time.Duration(values[3]) * time.Millisecond}
	m.send(c)
}
