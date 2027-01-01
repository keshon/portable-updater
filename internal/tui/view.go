package tui

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Gektor's Modern dark palette and cell geometry (MIT, Innokentiy Sokolov).
const (
	canvas       = "#11161C"
	surface      = "#1D2731"
	text         = "#D5DEE7"
	muted        = "#8E9CA9"
	accent       = "#79C8D0"
	selection    = "#334A5B"
	selectedText = "#F1F4F8"
	success      = "#A2C29B"
	warning      = "#F3D58A"
	danger       = "#EA9393"
	sep          = "  "
)

var labels = []string{"Repository", "Channel", "Release files", "Destination", "Executable", "Keep", "Extra backups", "Required files", "Name"}

func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

func line(value string, width int) string {
	value = ansi.Truncate(value, max(0, width), "…")
	return value + strings.Repeat(" ", max(0, width-lipgloss.Width(value)))
}

func (m *model) rows() []string {
	var rows []string
	switch m.page {
	case menu:
		restore := "Restore previous version"
		if !m.canRestore {
			restore += " (unavailable)"
		}
		actions := []string{"Update now", "Settings", "Preview changes", restore, "Storage"}
		if runtime.GOOS == "windows" {
			actions = append(actions, "Update Portable Updater")
		}
		return append(actions, "Exit")
	case storage:
		return m.storageRows()
	case settings:
		rows = append(rows, "Save & update")
		for i, v := range m.values() {
			if v == "" {
				v = "—"
			}
			rows = append(rows, fmt.Sprintf("%d   %-16s %s", i+1, labels[i], v))
		}
	case channels:
		return []string{"Stable releases only", "Include pre-releases", "Pre-releases only"}
	case packages:
		for _, a := range m.archives() {
			mark := "[ ]"
			if i := slices.Index(m.selected, a.Name); i >= 0 {
				mark = fmt.Sprintf("[%d]", i+1)
			}
			rows = append(rows, fmt.Sprintf("%s %6.1f MiB   %s", mark, float64(a.Size)/(1<<20), a.Name))
		}
	case details:
		return strings.Split(ansi.Hardwrap(clean(m.fullPath), max(1, m.width-8), true), "\n")
	case review:
		return m.reviewRows()
	}
	return rows
}

func (m *model) screenText() (string, string, string) {
	switch m.page {
	case storage:
		return "Storage", "", "↑↓ Move   Enter Change   Esc Menu"
	case folderInput:
		return "Download folder", "", "Enter Save   Esc Cancel"
	case removePrevious:
		return "Remove previous version?", "", "Y Delete copy   Esc Cancel"
	case selfUpdate:
		return "Portable Updater", "", m.selfHelp()
	case menu:
		return "Menu", m.path, "↑↓ Move   Enter Select   S Settings   R Restore   Esc Exit"
	case alternative:
		return "Incomplete release", "", "Y Use compatible build   S Settings   Esc Cancel"
	case discard:
		return "Discard unsaved changes?", "Your saved settings will stay unchanged.", "Y Discard   Esc Keep editing"
	case editing:
		return "Archive rule", m.asset, "Enter Select   Esc Back"
	case packages:
		help := "Space Toggle   P New main   X Clear   E Rule   / Find   ←→ Tag   Enter Use   Esc Back"
		if m.searching {
			help = "Type to filter   Enter Browse matches   Esc Clear"
		}
		summary := fmt.Sprintf("%s   %d selected   [1] Main", m.history[m.releaseIndex].Tag, len(m.selected))
		if m.incomplete {
			summary = m.history[m.releaseIndex].Tag + "   Incomplete set"
		}
		if m.query != "" && !m.searching {
			summary += "   / " + m.query
		}
		return "Release files", summary, help
	case working:
		if m.operation == "rollback" {
			return "Restoring previous version", "", "Wait for the restore to finish"
		}
		if m.operation == "releases" {
			return "Loading release files", "", "/ Find   Esc Cancel"
		}
		if m.operation == "preview" {
			return "Preview changes", "", "S Settings   Esc Cancel"
		}
		return "Update", "", "S Settings   Esc Cancel before installation"
	case details:
		return "Full path", "Relative to " + m.draft.Runtime, "↑↓ Scroll   Esc Back"
	case review:
		if m.allChanges {
			return "All changes", "", "↑↓ Move   Enter Full path   Esc Back"
		}
		return "Review changes", "", "↑↓←→ Move   Enter Select   S Settings   Esc Cancel"
	case rollback:
		return "Restore previous version?", "Settings in the application folder will go back to the saved version. Files outside it stay as they are.", "Y Restore   Esc Cancel"
	case unpack:
		return "Allow downloaded executable?", "To unpack this release, the updater must run the downloaded program from " + m.draft.Rules.Source.Repository + ". Continue only if you trust this publisher. The command uses " + strings.Join(m.draft.Rules.Unpack.Arguments, " "), "Y Allow this run   Esc Cancel"
	case failed:
		return "Operation failed", "Read the message below before trying again.", "S Settings   Enter Menu   Esc Exit"
	default:
		help := "Space Menu   S Settings"
		if m.canRestore {
			help += "   R Restore"
		}
		return "Result", "", help + "   Esc Exit"
	}
}

func paint(s, fg, bg string, bold bool) string {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(fg)).Background(lipgloss.Color(bg)).Bold(bold).Render(s)
}

func (m *model) View() tea.View {
	if m.width < 32 || m.height < 10 {
		return m.frame([]string{paint(line(" Resize to 32 × 10", max(1, m.width)), warning, surface, true)}, nil, max(1, m.width))
	}
	switch m.page {
	case selfUpdate, review, alternative, working, finished, rollback, failed, menu, discard, unpack, storage, folderInput, removePrevious:
		return m.statusView()
	}
	if m.page == settings || m.page == channels || m.page == editing && m.field != 10 {
		return m.formView()
	}
	width := max(8, m.width)
	height := max(5, m.height)
	var body []string
	add := func(s, fg, bg string, bold bool) {
		body = append(body, panelRow(s, fg, bg, width, bold))
	}
	wrap := func(s, fg string, limit int) {
		for i, part := range strings.Split(ansi.Wrap(clean(s), width-4, ""), "\n") {
			if i >= limit {
				break
			}
			add(part, fg, surface, false)
		}
	}
	title, subtitle, help := m.screenText()
	body = m.header(title, width)
	if m.page == editing {
		add("Original archive", accent, surface, true)
	}
	wrap(subtitle, muted, max(1, height/5))
	if height >= 16 {
		add("", text, surface, false)
	}
	if m.page == editing {
		add("Filename rule", accent, surface, true)
	}
	if m.page == editing || m.searching {
		add(m.input.View(), accent, surface, false)
	}
	if m.page == editing {
		add("", text, surface, false)
		wrap("{build} matches digits.  {version} matches a dotted number.", muted, 2)
		if height >= 20 {
			add("", text, surface, false)
			add("Example", accent, surface, true)
			add("app-b{build}-win-x64.zip", text, surface, false)
		}
	}
	if m.page == details {
		wrap(m.fileReason, muted, 3)
	}
	if m.page == packages && height >= 20 {
		if len(m.selected) > 0 && !m.incomplete {
			add("Main    "+clean(m.selected[0]), accent, surface, true)
			for _, file := range m.selected[1:] {
				add("Extra   "+clean(file), text, surface, false)
			}
		} else if m.incomplete {
			add("Incomplete archive set", warning, surface, true)
		}
		add("", text, surface, false)
	}
	rows := m.rows()
	if m.page == packages && len(rows) == 0 {
		add("  No matching archives", warning, surface, false)
	}
	helpLines := m.footer(help, width)
	footer := len(helpLines)
	room := max(1, height-len(body)-footer-3)
	if m.note != "" {
		room = max(1, room-2)
	}
	start := max(0, min(m.cursor-room/2, len(rows)-room))
	for i := start; i < min(start+room, len(rows)); i++ {
		row := clean(rows[i])
		body = append(body, choiceRow(row, text, width, i == m.cursor))
	}
	if m.note != "" {
		if len(body) < height-footer-3 {
			add("", text, surface, false)
		}
		color := warning
		body = body[:min(len(body), max(1, height-footer-2))]
		wrap(m.note, color, max(1, height-footer-len(body)))
	}
	return m.frame(body, helpLines, width)
}

func displayRule(p string) string {
	p = strings.TrimSuffix(strings.TrimPrefix(p, "^"), "$")
	return strings.NewReplacer("[0-9]+([.][0-9]+)*", "{version}", "[0-9]+", "{build}", "\\.", ".", "[.]", ".", ".*", "*").Replace(p)
}

func (m *model) contextHint() string {
	hints := []string{"Check for a new build and install it. You can review changes to local files first.", "Choose where updates come from and which files you want to keep.", "Download the build and compare it with your files. You decide whether to install it.", "Replace the application folder with the saved copy, including its settings.", "Choose where downloads go and whether to save a copy for rollback.", "Check for a stable release of Portable Updater. Only this copy of updater.exe will change.", "Close the updater."}
	if !m.canRestore {
		hints[3] = "There is no saved version. To keep one next time, open Storage before updating."
	}
	if m.cursor == len(m.rows())-1 {
		return "Close the updater."
	}
	if m.cursor < len(hints) {
		return hints[m.cursor]
	}
	return ""
}

func (m *model) styleInput() {
	styles := m.input.Styles()
	state := styles.Focused
	base := lipgloss.NewStyle().Background(lipgloss.Color(canvas))
	state.Text = base.Foreground(lipgloss.Color(text))
	state.Prompt = base.Foreground(lipgloss.Color(accent))
	state.Placeholder = base.Foreground(lipgloss.Color(muted))
	styles.Focused, styles.Blurred = state, state
	m.input.SetStyles(styles)
}
