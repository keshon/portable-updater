package tui

import (
	"fmt"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Field numbers are stable shortcuts. Action zero follows the last field.
func (m *model) moveField(key string, n int) bool {
	pos := (m.cursor + n - 1) % n
	switch key {
	case "up", "shift+tab":
		pos = (pos + n - 1) % n
	case "down", "tab":
		pos = (pos + 1) % n
	case "home", "pgup":
		pos = 0
	case "end", "pgdown":
		pos = n - 1
	default:
		return false
	}
	m.cursor = (pos + 1) % n
	return true
}

func formColumns(width int) int {
	if width >= 100 {
		return width * 55 / 100
	}
	return width
}

func (m *model) resizeInput() {
	width := m.width - 7
	m.input.Prompt = "❯ "
	if m.page == editing && m.field != 10 {
		width = formColumns(m.width) - 27
		m.input.Prompt = ""
	}
	m.input.SetWidth(max(4, width))
}

func (m *model) fieldInfo(field int) (string, string, string) {
	switch field {
	case 0:
		return "Save & update", "Install the selected release now, or press S to save without downloading.", ""
	case 1:
		if m.draft.Rules.Source.Provider != "github" {
			return "Update source", "This application uses its own release service. The address comes from the built-in settings.", ""
		}
		return "GitHub repository", "Paste a repository URL or enter the owner and project name.", "ggml-org/llama.cpp"
	case 2:
		return "Release channel", "Choose whether to include test builds.", ""
	case 3:
		if m.draft.Rules.Source.Provider != "github" {
			return "Release files", "The publisher supplies a download for your selected channel. You do not need to choose a file.", ""
		}
		if m.draft.Rules.Package == "executable-unpack" {
			return "Release files", "This release comes as a Windows program. You will be asked before it runs to unpack the files.", ""
		}
		return "Release files", "Choose the main download first. Press Space to add any extra files it needs, such as CUDA libraries.", ""
	case 4:
		return "Application folder", "Enter the folder to replace, relative to the path below. Keep models and personal files outside this folder.", filepath.Dir(m.path)
	case 5:
		if m.draft.Rules.Platform == "linux" {
			return "Executable", "Enter the path to the x86-64 ELF program inside the application folder. It must have execute permission.", "bin/server"
		}
		return "Executable", "Enter the program you launch, relative to the application folder. Include any subfolders.", "llama-server.exe"
	case 6:
		return "Keep", "Copy these files or folders into the new version, replacing its defaults. Use | between paths.", "settings.ini | config"
	case 7:
		return "Extra backups", "Back up these paths from the folder containing the updater before installing. Copies stay in updater.backups until you remove them. Use | between paths.", "data/saves | profiles"
	case 8:
		if m.draft.Rules.Platform == "linux" {
			return "Required files", "Installation stops if a listed file is missing from the new build. Use | between paths.", "bin/server | lib/libapp.so"
		}
		return "Required files", "Installation stops if a listed file is missing from the new build. Separate paths with |", "llama.dll | ggml.dll"
	default:
		return "Display name", "This name appears at the top of the screen. Changing it leaves your folders alone.", "llama.cpp"
	}
}

func (m *model) formView() tea.View {
	width := m.width
	left := formColumns(width)
	wide := width != left
	focus := m.cursor
	if m.page == channels {
		focus = 2
	}
	editingField := m.page == editing
	if editingField {
		focus = m.field
	}
	title, description, example := m.fieldInfo(focus)
	values := m.values()
	newProject := m.original == nil
	heading := "Settings"
	if newProject {
		heading = "Set up"
	}
	var lines, info []string
	body := m.header(heading, width)

	blank := func(w int) string { return panelRow("", text, surface, w, false) }
	notice := func(value, fg string) string {
		out := panelRow(value, fg, surface, left, false)
		if wide {
			out += paint("│", selection, surface, false) + blank(width-left-1)
		}
		return out
	}
	status := ""
	if newProject {
		status = "Suggested from local files. Verify your build and channel."
		if m.draft.Rules.ID == "custom" {
			status = "Start with the GitHub repository for this application."
			if m.draft.Rules.Source.Repository != "" {
				status = "Custom installation"
			}
		}
	}
	if m.draft.Runtime != "" && (!wide || m.height < 20 || (focus == 0 && len(m.draft.Rules.Source.CompanionPatterns) > 1)) {
		if status != "" {
			status += "  "
		}
		status += "Update replaces " + clean(m.draft.Runtime) + " except paths in Keep."
	}
	if status != "" {
		for i, part := range strings.Split(ansi.Wrap(status, left-4, ""), "\n") {
			if i > 1 {
				break
			}
			body = append(body, notice(part, muted))
		}
	}
	infoWidth := width
	if wide {
		infoWidth = width - left - 1
	}
	detail := func(s, fg string, bold bool) {
		for _, part := range strings.Split(ansi.Wrap(clean(s), infoWidth-4, ""), "\n") {
			info = append(info, panelRow(part, fg, surface, infoWidth, bold))
		}
	}
	info = append(info, blank(infoWidth))
	spacious := wide && m.height >= 30 && m.note == ""
	detail(title, selectedText, true)
	if spacious {
		info = append(info, blank(infoWidth))
	}
	if focus == 2 {
		for i, c := range []string{"Stable", "Latest", "Nightly"} {
			if i > 0 && wide {
				info = append(info, blank(infoWidth))
			}
			current := m.draft.Channel == strings.ToLower(c)
			fg := text
			if m.page == channels && i == m.cursor {
				fg = accent
			}
			if current {
				c += " (current)"
			}
			if !wide && (m.page == channels && i != m.cursor || m.page != channels && !current) {
				continue
			}
			detail(c, fg, true)
			detail([]string{"Use the release the publisher recommends.", "Use the newest release, even if it is a test build.", "Only use builds the publisher marks as pre-releases."}[i], muted, false)
		}
	} else {
		detail(description, muted, false)
	}
	if example != "" {
		if focus != 0 && focus != 4 {
			example = "Example   " + example
		}
		detail(example, accent, false)
	}
	a := m.draft.Rules.Source
	if focus != 2 && a.AssetPattern != "" && (wide || focus == 3 || focus == 0) {
		info = append(info, blank(infoWidth))
		detail("Files to download", selectedText, true)
		if spacious {
			info = append(info, blank(infoWidth))
		}
		for _, p := range append([]string{a.AssetPattern}, a.CompanionPatterns...) {
			detail(displayRule(p), accent, false)
		}
	}
	if wide && m.draft.Runtime != "" && m.height >= 20 && !(focus == 0 && len(a.CompanionPatterns) > 1) {
		info = append(info, blank(infoWidth))
		detail("Before updating", warning, true)
		if spacious {
			info = append(info, blank(infoWidth))
		}
		detail("The folder "+m.draft.Runtime+" will be replaced. Only files listed under Keep carry over.", text, false)
	}
	selected := 0
	section := func(label string) {
		if m.height >= 21 && (wide || m.height >= 24) {
			lines = append(lines, blank(left))
		}
		lines = append(lines, sectionHeading(label, left))
		if spacious {
			lines = append(lines, blank(left))
		}
	}
	section("Source")
	for i, v := range values {
		f := i + 1
		if f == 4 {
			section("Installation")
		}
		if f == 8 {
			section("Advanced")
		}
		label := labels[i]
		if f == 3 && v == "0 selected" {
			v = "Choose archives"
		}
		isSelected := f == focus
		bg, fg, keyColor := surface, text, muted
		prefix := "   "
		if isSelected {
			selected = len(lines)
			prefix = " ❯ "
			bg, fg, keyColor = selection, selectedText, accent
		}
		labelColor := fg
		if v == "" {
			v = "Not set"
			if f >= 6 {
				v = "None"
			}
			fg = muted
		}
		key := fmt.Sprint(f)
		name := paint(prefix+key+" ", keyColor, bg, true) + paint(line(label, 18), labelColor, bg, isSelected)
		if f == 2 && m.page == channels {
			options := channelButtons(left-24, m.cursor)
			lines = append(lines, name+options+paint(strings.Repeat(" ", left-23-lipgloss.Width(options)), text, surface, false))
		} else if editingField && isSelected {
			input := paint(" ", text, canvas, false) + m.input.View()
			lines = append(lines, name+input+paint(strings.Repeat(" ", max(0, left-23-lipgloss.Width(input))), text, canvas, false))
		} else {
			lines = append(lines, name+paint(line(clean(v), left-25)+"  ", fg, bg, false))
		}
		if isSelected {
			lines[selected] = selectedRow(lines[selected], left)
		}
	}
	lines = append(lines, blank(left))
	if focus == 0 {
		selected = len(lines)
	}
	lines = append(lines, actionRow("Save & update", left, focus == 0))
	help := "↑↓ Move    Enter Select    S Save only    Esc Back"
	if editingField {
		help = "Enter Apply    Esc Cancel"
	}
	if m.page == channels {
		help = "←→ Choose    Enter Apply    Esc Cancel"
	}
	footer := m.footer(help, width)
	var notes []string
	if m.note != "" {
		notes = strings.Split(ansi.Wrap(clean(m.note), left-4, ""), "\n")
	}
	room := max(1, m.height-len(body)-len(footer)-len(notes))
	if !wide {
		room = max(1, room-min(len(info), max(0, room-13)))
	}
	start := max(0, min(selected-room/2, len(lines)-room))
	count := min(room, len(lines)-start)
	if wide {
		count = room
	}
	for i := 0; i < count; i++ {
		l := blank(left)
		if start+i < len(lines) {
			l = lines[start+i]
		}
		if wide {
			r := blank(infoWidth)
			if i < len(info) {
				r = info[i]
			}
			l += paint("│", selection, surface, false) + r
		}
		body = append(body, l)
	}
	if !wide {
		body = append(body, info[:min(len(info), max(0, m.height-len(body)-len(footer)-len(notes)))]...)
	}
	if len(body)+len(notes)+len(footer) < m.height {
		body = append(body, notice("", text))
	}
	for _, n := range notes {
		body = append(body, notice(n, warning))
	}
	return m.frame(body, footer, width)
}

func shortcutLine(part string, width int) string {
	var out strings.Builder
	out.WriteString(paint("  ", text, canvas, false))
	for i, group := range strings.Split(part, "    ") {
		if i != 0 {
			out.WriteString(paint("    ", text, canvas, false))
		}
		key, label, ok := strings.Cut(group, " ")
		out.WriteString(paint(key, accent, canvas, true))
		if ok {
			out.WriteString(paint(" "+label, text, canvas, false))
		}
	}
	out.WriteString(paint(strings.Repeat(" ", max(0, width-2-lipgloss.Width(part))), text, canvas, false))
	return out.String()
}
