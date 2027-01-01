package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// A list selection spans the panel, leaving a cell of surface on each edge.
func panelRow(s, fg, bg string, width int, bold bool) string {
	row := paint("  "+line(s, width-4)+"  ", fg, bg, bold)
	if bg == selection {
		return selectedRow(row, width)
	}
	return row
}

func sectionHeading(label string, width int) string {
	return panelRow(label, accent, surface, width, true)
}

func choiceRow(label, fg string, width int, focused bool) string {
	if focused {
		return panelRow("❯ "+label, selectedText, selection, width, true)
	}
	return panelRow("  "+label, fg, surface, width, false)
}

// Gektor Modern buttons own only the label and one cell on either side.
// Changing focus must never change their width.
func button(label string, width int, focused bool) string {
	if width < 3 {
		return paint(line(label, width), text, selection, focused)
	}
	label = " " + ansi.Truncate(label, width-2, "…") + " "
	if focused {
		return paint(label, surface, accent, true)
	}
	return paint(label, text, selection, false)
}

func actionRow(label string, width int, focused bool) string {
	control := button(label, width-4, focused)
	return paint("  ", text, surface, false) + control + paint(strings.Repeat(" ", width-2-ansi.StringWidth(control)), text, surface, false)
}

func channelButtons(width, current int) string {
	labels := []string{"Stable", "Latest", "Nightly"}
	if width < 13 {
		return button(labels[current], width, true)
	}
	if width < 28 {
		return button("‹ "+labels[current]+" ›", width, true)
	}
	parts := make([]string, len(labels))
	for i, label := range labels {
		parts[i] = button(label, width, i == current)
	}
	return strings.Join(parts, paint(" ", text, surface, false))
}

func reviewButtons(details string, width, focus int) string {
	primary := button("Update now", width, focus == 0)
	remaining := width - 6 - ansi.StringWidth(primary)
	if ansi.StringWidth(details)+2 > remaining {
		details = "All changes"
	}
	secondary := button(details, remaining, focus == 1)
	space := paint("  ", text, surface, false)
	return space + primary + space + secondary + paint(strings.Repeat(" ", remaining-ansi.StringWidth(secondary)+2), text, surface, false)
}
