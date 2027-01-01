package tui

import (
	"fmt"
	"github.com/keshon/portable-updater/internal/release"
	"math"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/keshon/portable-updater/internal/updater"
)

type panel struct {
	width int
	lines []string
}

func (p *panel) row(s, fg, bg string, bold bool) {
	p.lines = append(p.lines, panelRow(s, fg, bg, p.width, bold))
}
func (p *panel) gap()             { p.row("", text, surface, false) }
func (p *panel) heading(s string) { p.lines = append(p.lines, sectionHeading(s, p.width)) }
func (p *panel) paragraph(s, fg string) {
	for _, part := range strings.Split(ansi.Wrap(clean(s), p.width-4, ""), "\n") {
		p.row(part, fg, surface, false)
	}
}

// Both edges share the same two-cell inset as the frame.
func (p *panel) splitRow(left, right, fg string) {
	w := p.width - 4 - ansi.StringWidth(right)
	if w <= 1 {
		p.row(left, fg, surface, true)
		return
	}
	p.lines = append(p.lines, paint("  "+line(left, w), fg, surface, true)+paint(right+"  ", muted, surface, false))
}

func (p *panel) pair(label, value string) {
	if value == "" {
		return
	}
	labelWidth := min(16, p.width/3)
	key := paint("  "+line(label, labelWidth-1)+" ", muted, surface, false)
	valueWidth := p.width - 4 - labelWidth
	p.lines = append(p.lines, key+paint(line(clean(value), valueWidth)+"  ", text, surface, false))
}

func (m *model) releaseFiles() ([]release.Asset, int) {
	r := m.plan.Release
	if r.Asset.Name == "" {
		return nil, -1
	}
	assets := append([]release.Asset{r.Asset}, r.Companions...)
	for i, a := range assets {
		if a.Name == m.transfer.asset.Name {
			return assets, i
		}
	}
	return assets, -1
}

func (m *model) installation(p *panel) {
	p.heading("Installation")
	p.gap()
	a := m.draft.Rules.Source
	spacious := m.page == working && m.height >= 28
	for _, field := range [][2]string{{"Folder", m.draft.Runtime}, {"Executable", m.draft.Rules.Executable}, {"Channel", m.draft.Channel}, {"Source", a.Repository}} {
		if field[1] == "" {
			continue
		}
		p.pair(field[0], field[1])
		if spacious {
			p.gap()
		}
	}
	if m.plan.Release.Tag != "" && (m.page == alternative || m.page == working || m.page == finished || m.page == failed) {
		p.pair("Release", m.plan.Release.Tag)
	}
	if m.page == rollback || m.operation == "rollback" && m.page == working {
		p.pair("Last record", m.installed)
	}
	p.gap()
	if m.plan.Release.Asset.Name != "" && (m.page == alternative || m.page == working || m.page == finished || m.page == failed) {
		assets, current := m.releaseFiles()
		var total int64
		for _, asset := range assets {
			total += asset.Size
		}
		if spacious && m.height >= 32 {
			p.gap()
		}
		p.splitRow("Release files", fmt.Sprintf("%.1f MiB total", float64(total)/(1<<20)), accent)
		p.gap()
		complete := m.page == finished && m.plan.Status == "installed"
		if m.page == working {
			complete = m.phase == updater.Preparing || m.phase == updater.Comparing || m.phase == updater.Applying
		}
		for i, asset := range assets {
			if i > 0 && spacious && m.height >= 32 {
				p.gap()
			}
			mark, fg := " ", muted
			switch {
			case complete || m.page == working && i < current:
				mark, fg = "✓", success
			case m.page == working && m.phase == updater.Downloading && i == current:
				mark, fg = "❯", selectedText
			case m.page != working:
				fg = text
			}
			parts := strings.Split(ansi.Wrap(clean(asset.Name), p.width-6, ""), "\n")
			for _, part := range parts {
				p.row(mark+" "+part, fg, surface, mark == "❯")
				mark = " "
			}
		}
	} else if a.AssetPattern != "" && m.page != rollback && (m.operation != "rollback" || m.page == menu) {
		p.heading("Build rules")
		p.gap()
		p.paragraph(displayRule(a.AssetPattern), text)
		for _, pattern := range a.CompanionPatterns {
			p.paragraph(displayRule(pattern), muted)
		}
	}
}

func (m *model) progressRows(p *panel) {
	steps := []string{"Find release", "Download files", "Prepare build", "Compare files", "Install update"}
	phases := []updater.Phase{updater.Resolving, updater.Downloading, updater.Preparing, updater.Comparing, updater.Applying}
	if m.operation == "preview" {
		steps = steps[:4]
	}
	if m.operation == "rollback" {
		steps = []string{"Check previous copy", "Restore application folder"}
		phases = []updater.Phase{"", updater.Applying}
	}
	if m.operation == "releases" {
		steps = []string{"Read release history"}
	}
	current := 0
	for i := range steps {
		if m.phase == phases[i] {
			current = i
		}
	}
	if m.operation == "releases" {
		p.heading("GitHub")
	} else {
		p.splitRow(fmt.Sprintf("Step %d of %d", current+1, len(steps)), fmt.Sprintf("%02d:%02d", m.seconds/60, m.seconds%60), accent)
	}
	compact := m.height < 15 && m.phase == updater.Downloading
	if !compact {
		p.gap()
	}
	for i, step := range steps {
		if compact && i != current {
			continue
		}
		if i > 0 && m.height >= 28 {
			p.gap()
		}
		switch {
		case i < current:
			p.row("✓ "+step, success, surface, false)
		case i == current:
			p.row("❯ "+step, selectedText, selection, true)
		default:
			p.row("  "+step, muted, surface, false)
		}
	}
	p.gap()
	t := m.transfer
	if m.phase == updater.Downloading && t.asset.Size > 0 {
		if m.operation == "preview" && m.width >= 100 && m.height >= 24 && m.draft.Rules.Source.Repository != "" {
			p.gap()
			if m.height >= 28 {
				p.gap()
			}
		}
		if m.height >= 32 {
			p.gap()
		}
		assets, index := m.releaseFiles()
		title := "Current file"
		if index >= 0 {
			title = fmt.Sprintf("File %d of %d", index+1, len(assets))
		}
		size := fmt.Sprintf("%.1f / %.1f MiB", float64(t.bytes)/(1<<20), float64(t.asset.Size)/(1<<20))
		if p.width >= 44 {
			p.splitRow(title, size, accent)
		} else {
			p.row(size, muted, surface, false)
		}
		if m.height >= 24 {
			p.gap()
		}
		p.row(clean(t.asset.Name), text, surface, false)
		if m.height >= 28 {
			p.gap()
		}
		p.meter(t.bytes, t.asset.Size)
		if m.height >= 22 {
			p.gap()
		}
	}
	switch m.operation {
	case "rollback":
		p.paragraph("Keep the application closed until restoration finishes.", warning)
	case "preview":
		p.paragraph("Preview only. The application folder stays unchanged.", muted)
	case "releases":
		if m.filterPending {
			input := m.input
			input.SetWidth(max(4, p.width-8))
			p.row(input.View(), accent, surface, false)
		} else {
			p.paragraph("Press / to start filtering while the list loads.", muted)
		}
	default:
		if m.phase == updater.Applying {
			p.paragraph("Keep the application closed until installation finishes.", warning)
		}
	}
}

func (p *panel) meter(done, total int64) {
	const suffix = 6 // two spaces and a four-cell percentage
	cells := p.width - 4 - suffix
	ratio := min(1.0, max(0.0, float64(done)/float64(total)))
	filled := int(float64(cells) * ratio)
	percent := min(99, int(math.Round(ratio*100)))
	if done >= total {
		percent = 100
	}
	p.lines = append(p.lines, paint("  "+strings.Repeat("━", filled), accent, surface, true)+paint(strings.Repeat("━", cells-filled), selection, surface, false)+paint(fmt.Sprintf("  %3d%%  ", percent), selectedText, surface, true))
}

func (m *model) outcome(p *panel) {
	title, message := "Up to date", "The selected build is already installed."
	switch {
	case m.operation == "rollback":
		title = "Previous version restored"
		message = "Your files outside the application folder stayed in place. Open the app to check its settings."
	case m.plan.Status == "installed":
		title = "Update installed"
		message = "Open the application with your usual launcher to verify the new build."
	case m.plan.Status == "newer":
		title = "Newer version kept"
		message = "Your copy is newer than the selected release. We left it in place."
	}
	p.row("✓ "+title, success, surface, true)
	p.gap()
	if m.operation != "rollback" && m.plan.Status != "newer" {
		p.pair("Version", m.plan.Release.Tag)
	}
	if m.plan.Status == "installed" && len(m.plan.Changes) > 0 {
		p.pair("File changes", fmt.Sprint(len(m.plan.Changes)))
	}
	p.pair("Elapsed", fmt.Sprintf("%02d:%02d", m.seconds/60, m.seconds%60))
	if m.canRestore {
		p.pair("Rollback", "Available")
		if m.original != nil && m.original.Instance.Previous != nil {
			p.paragraph(m.original.Instance.Previous.Path, muted)
		}
	} else {
		p.pair("Rollback", "Unavailable")
	}
	p.gap()
	if m.height >= 26 {
		p.heading("Next steps")
		p.gap()
	}
	p.paragraph(message, text)
	p.gap()
	if m.remaining > 0 {
		p.row(fmt.Sprintf("Closing in %d s   Space for menu", m.remaining), accent, surface, true)
	}
}

func (m *model) statusView() tea.View {
	width := max(32, m.width)
	split := width >= 100
	left := panel{width: formColumns(width)}
	right := panel{width: width}
	if split {
		right.width = width - left.width - 1
	}
	title, _, help := m.screenText()
	foot := m.footer(help, width)
	room := m.height - len(m.header(title, width)) - len(foot)
	if m.height >= 20 {
		left.gap()
		right.gap()
	}
	switch m.page {
	case selfUpdate:
		m.selfPanels(&left, &right, split, room)
	case review:
		contentHeight := room
		if room >= 6 {
			contentHeight--
		}
		m.reviewPanels(&left, &right, contentHeight, split)
		left.lines = left.lines[:min(contentHeight, len(left.lines))]
		if !split {
			contentHeight -= len(left.lines)
		}
		right.lines = right.lines[:min(contentHeight, len(right.lines))]
	case storage, folderInput, removePrevious:
		m.storagePanel(&left, &right, split)
	case menu:
		rows := m.rows()
		if room > len(rows) {
			left.heading("Actions")
		}
		if room > len(rows)+1 {
			left.gap()
		}
		start := max(0, m.cursor-room+1)
		for i, v := range rows {
			if i < start {
				continue
			}
			fg := text
			if i == 3 && !m.canRestore {
				fg = muted
			}
			left.lines = append(left.lines, choiceRow(v, fg, left.width, i == m.cursor))
			if m.height >= 26 {
				left.gap()
			}
		}
		left.gap()
		if split {
			right.heading(m.rows()[min(m.cursor, len(m.rows())-1)])
			right.gap()
			right.paragraph(m.contextHint(), text)
			right.gap()
		} else {
			left.paragraph(m.contextHint(), muted)
		}
		right.heading("This installation")
		right.gap()
		right.pair("Last install", m.installed)
		right.paragraph(m.path, muted)
		right.gap()
	case working:
		m.progressRows(&left)
	case finished:
		m.outcome(&left)
	case rollback:
		title = "Restore previous version"
		left.row("Go back to the saved version?", warning, surface, true)
		left.gap()
		left.paragraph("Close the application before continuing.", text)
		left.gap()
		left.heading("Will be restored")
		left.paragraph("Application files and settings inside "+m.draft.Runtime, text)
		left.gap()
		left.heading("Will stay current")
		left.paragraph("External saves, models and other files outside the application folder.", text)
		left.gap()
		left.paragraph("The next update can install this release again.", warning)
		right.heading("Saved version")
		right.gap()
		if m.original != nil && m.original.Instance.Previous != nil {
			b := m.original.Instance.Previous
			if b.Receipt != nil {
				right.pair("Version", b.Receipt.Tag)
			}
			right.paragraph(b.Path, text)
		}
		right.paragraph("No download required.", muted)
		right.gap()
	case failed:
		left.row("Operation failed", danger, surface, true)
		left.gap()
		left.paragraph(m.note, text)
		left.gap()

	case alternative:
		left.row("Missing release files", warning, surface, true)
		left.gap()
		left.paragraph(m.proposal.Latest+" does not have all selected files.", text)
		left.gap()
		left.heading("Use " + clean(m.proposal.Candidate.Tag) + " instead?")
		left.gap()
		left.paragraph("This is the newest release in this channel with all the files you chose. Your installed version may be newer.", text)
		left.gap()
		left.paragraph("This choice applies once. Your channel stays the same.", muted)
	case discard, unpack:
		_, hint, _ := m.screenText()
		left.heading("Confirmation")
		left.gap()
		left.paragraph(hint, warning)
	}
	if m.note != "" && m.page != failed {
		if len(left.lines) > m.height-9 {
			left.lines = left.lines[:max(1, m.height-9)]
		}
		left.gap()
		left.paragraph(m.note, warning)
	}
	if m.page != selfUpdate && m.page != review && m.page != storage && m.page != folderInput && m.page != removePrevious {
		m.installation(&right)
	}
	body := m.header(title, width)
	if split {
		for i := 0; i < room; i++ {
			if i >= len(left.lines) {
				left.gap()
			}
			if i >= len(right.lines) {
				right.gap()
			}
			body = append(body, left.lines[i]+paint("│", selection, surface, false)+right.lines[i])
		}
	} else {
		body = append(body, left.lines...)
		if len(left.lines)+4 <= room {
			body = append(body, right.lines...)
		}
	}
	return m.frame(body, foot, width)
}
