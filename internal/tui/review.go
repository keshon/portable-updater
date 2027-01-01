package tui

import (
	tea "charm.land/bubbletea/v2"
	"fmt"
	"github.com/keshon/portable-updater/internal/updater"
)

// Keep the plan in its original order, including files hidden in the summary.
func (m *model) reviewFiles() []updater.Change {
	if m.allChanges {
		return m.plan.Changes
	}
	var files []updater.Change
	for _, c := range m.plan.Changes {
		if c.Effect == "remove" {
			files = append(files, c)
		}
	}
	for _, c := range m.plan.Changes {
		if c.Effect == "remove" {
			continue
		}
		if c.Action == "modified" || c.Action == "missing" || c.Action == "untracked" && !m.plan.FirstUpdate {
			files = append(files, c)
		}
	}
	return files
}

func reviewLabel(c updater.Change) string {
	switch {
	case c.Effect == "remove":
		return "removed"
	case c.Action == "modified":
		return "overwritten"
	case c.Action == "missing":
		return "restored"
	case c.Effect == "add":
		return "added"
	default:
		return "replaced"
	}
}

func fileReason(c updater.Change) string {
	switch {
	case c.Effect == "remove" && c.Action == "modified":
		return "You changed this file. The new release leaves it out, so updating will delete your copy."
	case c.Effect == "remove":
		return "The new release leaves this file out. Updating will delete your copy."
	case c.Action == "modified":
		return "Updating will overwrite your local edits."
	case c.Action == "missing":
		return "This file is missing from your folder. Updating will put it back."
	case c.Effect == "add":
		return "Updating will add this file."
	case c.Action == "untracked":
		return "Updating will replace your copy. The updater has no record of the original file to check for edits."
	default:
		return "Updating will replace this file with the new version."
	}
}

func (m *model) reviewRows() []string {
	files := m.reviewFiles()
	rows := make([]string, 0, len(files)+2)
	format := "Will be %-13s%s"
	if formColumns(m.width) < 48 {
		format = "%-13s%s"
	}
	for _, c := range files {
		rows = append(rows, fmt.Sprintf(format, reviewLabel(c), clean(c.Path)))
	}
	if !m.allChanges {
		rows = append(rows, "Update now", fmt.Sprintf("View all changes (%d)", len(m.plan.Changes)))
	}
	return rows
}

func (m *model) reviewKey(key string) tea.Cmd {
	if key == "s" {
		m.show(settings)
		return nil
	}
	if !m.allChanges && (key == "left" || key == "right") {
		first := len(m.reviewFiles())
		if m.cursor >= first {
			m.cursor = first
			if key == "right" {
				m.cursor++
			}
		}
		return nil
	}
	if key != "enter" {
		return nil
	}

	files := m.reviewFiles()
	if m.cursor < len(files) {
		c := files[m.cursor]
		m.fullPath, m.fileReason = c.Path, fileReason(c)
		m.returnCursor = m.cursor
		m.show(details)
	} else if !m.allChanges && m.cursor == len(files)+1 {
		m.allChanges = true
		m.cursor = 0
	} else if !m.allChanges && m.cursor == len(files) && m.plan.Token != "" {
		return m.begin("install", m.plan.Token)
	}
	return nil
}

func (m *model) reviewPanels(left, right *panel, room int, split bool) {
	files := m.reviewFiles()
	rows := m.reviewRows()
	counts := map[string]int{}
	for _, c := range m.plan.Changes {
		counts[c.Effect]++
	}
	spacious := room >= 16
	left.heading("Update to " + clean(m.plan.Release.Tag))
	if spacious {
		left.gap()
	}
	if room >= 11 {
		for _, effect := range []string{"replace", "add", "remove"} {
			left.row(fmt.Sprintf("%4d  will be %s", counts[effect], reviewLabel(updater.Change{Effect: effect})), text, surface, false)
		}
		left.gap()
	} else {
		left.row(fmt.Sprintf("%d replacements  +%d  -%d", counts["replace"], counts["add"], counts["remove"]), text, surface, false)
	}
	if m.allChanges {
		left.splitRow("All changes", fmt.Sprintf("%d / %d", m.cursor+1, len(files)), accent)
	} else if len(files) > 0 {
		left.splitRow("Check before updating", fmt.Sprint(len(files)), warning)
	} else if m.plan.FirstUpdate {
		left.row("First update in this folder", warning, surface, true)
	} else {
		left.heading("Actions")
	}
	if spacious {
		left.gap()
	}
	available := room - len(left.lines)
	if !m.allChanges {
		available-- // Both actions share one row.
	}
	gap := !m.allChanges && len(files) > 0 && available >= 2
	if gap {
		available--
	}
	available = max(1, available)
	start := max(0, min(m.cursor-available/2, len(files)-available))
	for i := start; i < min(start+available, len(files)); i++ {
		fg := text
		if files[i].Effect == "remove" {
			fg = danger
		}
		left.lines = append(left.lines, choiceRow(rows[i], fg, left.width, i == m.cursor))
	}
	if !m.allChanges {
		if gap {
			left.gap()
		}
		left.lines = append(left.lines, reviewButtons(rows[len(files)+1], left.width, m.cursor-len(files)))
	}
	if !split && len(left.lines)+4 > room {
		return
	}

	if m.cursor < len(files) {
		c := files[m.cursor]
		right.splitRow("Selected file", "Enter  Full path", accent)
		right.gap()
		right.paragraph(c.Path, text)
		right.gap()
		right.paragraph(fileReason(c), warning)
		if c.Effect != "add" {
			right.gap()
			right.paragraph("To keep your copy, add this path to Keep in Settings.", muted)
		}
	} else if m.cursor == len(files) {
		right.heading("Update now")
		right.gap()
		right.paragraph("Apply all changes to "+m.plan.Destination+", including files outside this summary.", text)
	} else {
		right.heading("All changes")
		right.gap()
		right.paragraph("Inspect every file before you decide. Press Esc to return to the summary.", text)
	}
	if m.plan.FirstUpdate {
		right.gap()
		right.heading("First update")
		right.gap()
		right.paragraph("This folder already contains files. The updater cannot tell which ones you edited. Check the full list if you customized this installation.", muted)
	}
}
