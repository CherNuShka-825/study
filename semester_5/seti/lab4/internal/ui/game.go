package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/cheat"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/game"
)

const (
	cellWidth         = 2
	boardBorderWidth  = 2
	boardBorderRows   = 2
	viewTitleRows     = 2
	viewportLabelRows = 1
	emptyCell         = "  "
	headCell          = "[]"
	foodCell          = "()"
	foodColor         = "214"
	headTextColor     = "0"
)

func roleName(r game.Role) string {
	switch r {
	case game.Master:
		return "MASTER"
	case game.Deputy:
		return "DEPUTY"
	default:
		return "NORMAL"
	}
}

func statusName(s game.Status) string {
	if s == game.Playing {
		return "PLAYING"
	}
	return "VIEWING"
}

func renderSnakeCell(i int, head bool) string {
	style := lipgloss.NewStyle().Background(lipgloss.Color(snakeColor(i)))
	if head {
		return style.Foreground(lipgloss.Color(headTextColor)).Bold(true).Render(headCell)
	}
	return style.Render(emptyCell)
}

func buildCells(s game.State) map[game.Point]string {
	cells := make(map[game.Point]string)
	food := lipgloss.NewStyle().Foreground(lipgloss.Color(foodColor)).Render(foodCell)
	for p := range s.Food {
		cells[p] = food
	}
	for i, id := range s.IDs() {
		sn, ok := s.Snakes[id]
		if !ok {
			continue
		}
		head, body := renderSnakeCell(i, true), renderSnakeCell(i, false)
		for j, p := range sn.Body {
			if j == 0 {
				cells[p] = head
			} else {
				cells[p] = body
			}
		}
	}
	return cells
}

func (m Model) viewportPosition(w, h int) (int, int) {
	s, c := m.snapshot.State, m.snapshot.Config
	x := max(0, min(m.panX, c.Width-w))
	y := max(0, min(m.panY, c.Height-h))
	if own, ok := s.Snakes[m.snapshot.ID]; ok && len(own.Body) > 0 {
		head := own.Body[0]
		x = max(0, min(c.Width-w, head.X-w/2))
		y = max(0, min(c.Height-h, head.Y-h/2))
	}
	return x, y
}

func renderBoard(cells map[game.Point]string, x, y, w, h int) string {
	var b strings.Builder
	horizontal := strings.Repeat("─", w*cellWidth)
	b.WriteString("┌" + horizontal + "┐\n")
	for row := y; row < y+h; row++ {
		b.WriteString("│")
		for col := x; col < x+w; col++ {
			if cell, ok := cells[game.Point{X: col, Y: row}]; ok {
				b.WriteString(cell)
			} else {
				b.WriteString(emptyCell)
			}
		}
		b.WriteString("│\n")
	}
	b.WriteString("└" + horizontal + "┘")
	return b.String()
}

func (m Model) gameHeader() string {
	s, c := m.snapshot.State, m.snapshot.Config
	var b strings.Builder
	fmt.Fprintf(&b, "%s | tick %d ms | state %d | food %d / %d (actual / target)", safeText(m.snapshot.Name), c.Delay.Milliseconds(), s.Order, len(s.Food), c.Food+len(s.Snakes))
	ids := s.IDs()
	ranking := slices.Clone(ids)
	slices.SortStableFunc(ranking, func(a, b int32) int {
		return cmp.Compare(s.Players[b].Score, s.Players[a].Score)
	})
	for _, id := range ranking {
		i := slices.Index(ids, id)
		p := s.Players[id]
		marker := " "
		if id == m.snapshot.ID {
			marker = "*"
		}
		fmt.Fprintf(&b, "\n%s %s  %s / %s  %d", marker, colorText(i, safeText(p.Name)), roleName(p.Role), statusName(p.Status), p.Score)
	}
	return fitText(b.String(), m.width)
}

func (m Model) gameFooter() string {
	p := m.snapshot.State.Players[m.snapshot.ID]

	action := "move camera"
	if p.Status == game.Playing {
		action = "move"
	}

	text := fmt.Sprintf("[WASD/↑↓←→] %s  [V] watch/play  [Q] leave", action)
	if p.Role == game.Master {
		text += "  [R] invite robot"
	}
	items := []struct {
		flag cheat.Modes
		name string
	}{
		{cheat.AntiDeath, "F1 AntiDeath"},
		{cheat.Autopilot, "F2 Auto"},
	}
	labels := make([]string, 0, len(items))
	for _, item := range items {
		status := "OFF"
		if m.snapshot.Cheats.Has(item.flag) {
			status = "ON"
		}
		labels = append(labels, fmt.Sprintf("%s:%s", item.name, status))
	}
	text += "\n" + strings.Join(labels, "  ")
	if m.snapshot.CheatReturning {
		text += "  [respawning]"
	}
	return fitText(text, m.width)
}

func (m Model) gameView() string {
	if !m.snapshot.HasState {
		return "Waiting for state…"
	}
	if m.width < cellWidth+boardBorderWidth {
		return "Terminal is too small. Resize the window."
	}
	s, c := m.snapshot.State, m.snapshot.Config
	header, footer := m.gameHeader(), m.gameFooter()
	reserved := viewTitleRows + boardBorderRows + lipgloss.Height(header) + lipgloss.Height(footer)
	if notices := m.statusMessages(); notices != "" {
		reserved += lipgloss.Height(notices)
	}
	w := min(c.Width, (m.width-boardBorderWidth)/cellWidth)
	h := min(c.Height, m.height-reserved)

	if w < c.Width || h < c.Height {
		h = min(c.Height, m.height-reserved-viewportLabelRows)
	}
	if w < minViewport || h < minViewport {
		return "Terminal is too small. Resize the window."
	}
	x, y := m.viewportPosition(w, h)
	var b strings.Builder
	b.WriteString(header + "\n")
	if w < c.Width || h < c.Height {
		label := fmt.Sprintf("View x=%d..%d y=%d..%d / %dx%d", x, x+w-1, y, y+h-1, c.Width, c.Height)

		b.WriteString(lipgloss.NewStyle().MaxWidth(m.width).Render(label) + "\n")
	}
	b.WriteString(renderBoard(buildCells(s), x, y, w, h))
	b.WriteString("\n" + footer)
	return b.String()
}
