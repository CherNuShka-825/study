package ui

import (
	"fmt"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/game"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/session"
)

func fitText(text string, width int) string {
	return lipgloss.NewStyle().Width(max(1, width)).Render(text)
}

func safeMultiline(text string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && unicode.IsControl(r) {
			return '�'
		}
		return r
	}, text)
}

func (m Model) statusMessages() string {
	var messages []string
	if m.snapshot.Error != "" {
		messages = append(messages, errorStyle.Render(fitText(safeMultiline(m.snapshot.Error), m.width)))
	}
	if m.notice != "" {
		messages = append(messages, errorStyle.Render(fitText(safeMultiline(m.notice), m.width)))
	}
	if m.snapshot.Warning != "" {
		warning := "Network warning: " + strings.ReplaceAll(safeMultiline(m.snapshot.Warning), "\n", " | ")
		messages = append(messages, warningStyle.MaxWidth(max(1, m.width)).Render(warning))
	}
	return strings.Join(messages, "\n")
}

func (m Model) View() tea.View {
	var b strings.Builder
	b.WriteString(titleStyle.Render(fmt.Sprintf("SNAKE")))
	b.WriteString("\n\n")
	switch m.snapshot.Mode {
	case session.Connecting:
		b.WriteString("Connecting to " + safeText(m.snapshot.Name) + "… [Esc] cancel")
	case session.Recovering:
		b.WriteString("Looking for a replacement MASTER… [Esc] cancel")
	case session.Leaving:
		b.WriteString("Leaving game…")
	case session.Playing:
		b.WriteString(m.gameView())
	case session.Menu:
		switch m.screen {
		case menu:
			b.WriteString("1  Create local game\n2  Find games (LAN + course)\n3  Create on course server\nQ  Quit\n")
		case catalog:
			b.WriteString(m.catalogView())
		case create, remote:
			b.WriteString(m.formView())
		}
	}
	if messages := m.statusMessages(); messages != "" {
		b.WriteString("\n" + messages)
	}
	v := tea.NewView(b.String())
	v.AltScreen = true
	return v
}

func (m Model) formView() string {
	labels := []string{"Player name", "Game name", "Width", "Height", "Static food", "Tick (ms)"}
	count := formFields
	if m.screen == remote {
		count = 2
	}
	var b strings.Builder
	for i := range count {
		marker := "  "
		if i == m.focus {
			marker = "> "
		}
		fmt.Fprintf(&b, "%s%-13s %s\n", marker, labels[i], m.inputs[i].View())
	}
	b.WriteString("\nTab / Shift+Tab: field  Enter: create  Esc: back")
	return b.String()
}

func (m Model) catalogView() string {
	var b strings.Builder
	mode := "PLAYING"
	if m.viewing {
		mode = "VIEWING"
	}
	fmt.Fprintf(&b, "Player: %s\nJoin as: %s\n\n", m.inputs[0].View(), mode)
	if !m.snapshot.Course.IsValid() {
		b.WriteString(mutedStyle.Render("Course IPv4 address unavailable; LAN discovery continues") + "\n")
	} else if !m.snapshot.CourseResponding {
		b.WriteString(mutedStyle.Render("No recent reply from course; LAN discovery continues") + "\n")
	}
	entries := m.snapshot.Games
	if len(entries) == 0 {
		b.WriteString("No games found\n")
	}
	rows := max(1, min(maxCatalogRows, m.height-10))
	start := max(0, m.selection-rows+1)
	for i := start; i < min(len(entries), start+rows); i++ {
		e := entries[i]
		line := fmt.Sprintf("%s  %s  %d/%d  %dx%d", safeText(e.Key.Name), e.Key.Endpoint, e.Players, game.MaxPlayers, e.Config.Width, e.Config.Height)
		if e.Players >= game.MaxPlayers {
			line += " [full]"
		} else if !e.CanJoin {
			line += " [view only]"
		}
		if i == m.selection {
			line = selectedStyle.Render("> " + line)
		} else {
			line = "  " + line
		}
		b.WriteString(line + "\n")
	}
	b.WriteString("\n↑/↓ select  Tab focus  Ctrl+V change status  Enter join  Esc back")
	return b.String()
}

func snakeColor(i int) string { return snakeColors[i%len(snakeColors)] }

func colorText(i int, s string) string {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(snakeColor(i))).Render(s)
}

func safeText(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return '�'
		}
		return r
	}, s)
}
