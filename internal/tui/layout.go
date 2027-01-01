package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func selectedRow(content string, width int) string {
	edge := paint(" ", text, surface, false)
	return edge + ansi.Cut(content, 1, width-1) + edge
}

func (m *model) header(title string, width int) []string {
	if name := clean(m.draft.Name); name != "" {
		title += "  /  " + name
	}
	brand := "Portable Updater"
	if m.version != "" {
		brand += sep + clean(m.version)
	}
	if m.self.offer.Available && m.page != selfUpdate {
		brand = "Updater " + clean(m.self.offer.Tag) + " available"
	}
	right := ""
	if width-lipgloss.Width(brand) > 38 {
		right = paint(brand+"  ", muted, canvas, false)
	}
	heading := paint("  "+line(title, width-4-lipgloss.Width(right))+"  ", selectedText, canvas, true) + right
	if m.height < 26 {
		return []string{heading}
	}
	blank := paint(strings.Repeat(" ", width), text, canvas, false)
	return []string{blank, heading, blank}
}

func (m *model) footer(help string, width int) []string {
	var rows []string
	blank := paint(strings.Repeat(" ", width), text, canvas, false)
	if m.height >= 26 {
		rows = append(rows, blank)
	}
	current := ""
	for _, group := range strings.Split(strings.ReplaceAll(help, "    ", "   "), "   ") {
		if current != "" && lipgloss.Width(current)+4+lipgloss.Width(group) > width-4 {
			rows = append(rows, shortcutLine(current, width))
			current = ""
		}
		if current != "" {
			current += "    "
		}
		current += ansi.Truncate(group, width-4, "…")
	}
	rows = append(rows, shortcutLine(current, width))
	if m.height >= 26 {
		rows = append(rows, blank)
	}
	return rows
}

func (m *model) frame(body, footer []string, width int) tea.View {
	height := max(1, m.height)
	footer = footer[:min(height, len(footer))]
	room := height - len(footer)
	body = body[:min(len(body), room)]
	blank := paint(strings.Repeat(" ", width), text, surface, false)
	for len(body) < room {
		body = append(body, blank)
	}
	v := tea.NewView(strings.Join(append(body, footer...), "\n"))
	v.AltScreen = true
	return v
}
