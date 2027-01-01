package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/keshon/portable-updater/internal/config"
	"github.com/keshon/portable-updater/internal/updater"
)

func (m *model) openStorage() {
	m.show(storage)
	m.retained = "None"
	if m.original != nil && m.original.Instance.Previous != nil {
		size, err := updater.PreviousSize(m.original)
		if err != nil {
			m.note = err.Error()
			m.retained = "Check folder"
			return
		}
		m.retained = fmt.Sprintf("%.2f MiB", float64(size)/(1<<20))
	}
}

func (m *model) storageRows() []string {
	folder := "System TEMP"
	if m.draft.Scratch == "portable" {
		folder = "Beside the updater"
	} else if m.draft.Scratch != "" {
		folder = "Custom"
	}
	keep := "Off"
	if m.draft.KeepPrevious {
		keep = "On"
	}
	rows := []string{"Download folder          " + folder, "Keep previous version    " + keep}
	if m.original != nil && m.original.Instance.Previous != nil {
		rows = append(rows, "Delete saved copy        "+m.retained)
	}
	return rows
}

func (m *model) storageKey(key string) {
	if m.page == removePrevious {
		if key != "y" {
			return
		}
		p, unlock, err := updater.Open(m.original)
		if err == nil {
			err = p.ForgetPrevious()
			unlock()
		}
		if err == nil {
			var fresh *config.Config
			fresh, err = config.Load(m.path)
			if err == nil {
				m.original = fresh
			}
		}
		if err != nil {
			m.show(failed)
			m.note = err.Error()
			return
		}
		m.openStorage()
		return
	}
	if key != "enter" {
		return
	}
	switch m.cursor {
	case 0:
		m.show(folderInput)
		m.input.SetValue(m.draft.Scratch)
		m.input.CursorEnd()
		m.input.Focus()
	case 1:
		m.draft.KeepPrevious = !m.draft.KeepPrevious
		if err := m.save(); err != nil {
			m.draft.KeepPrevious = !m.draft.KeepPrevious
			m.note = err.Error()
			return
		}
		m.baseline = m.signature()
		m.note = "Saved"
	case 2:
		m.show(removePrevious)
	}
}

func (m *model) saveFolder() {
	path := strings.TrimSpace(m.input.Value())
	if path != "" && path != "portable" {
		info, err := os.Stat(path)
		if !filepath.IsAbs(path) || err != nil || !info.IsDir() {
			m.note = "Enter the full path to an existing folder."
			return
		}
		path = filepath.Clean(path)
	}
	old := m.draft.Scratch
	m.draft.Scratch = path
	if err := m.save(); err != nil {
		m.draft.Scratch = old
		m.note = err.Error()
		return
	}
	m.baseline = m.signature()
	m.show(storage)
	m.note = "Saved"
}

func (m *model) storagePanel(left, right *panel, split bool) {
	if !split {
		right = left
	}
	if m.page == removePrevious {
		left.heading("Delete the saved version?")
		left.gap()
		left.paragraph(m.original.Instance.Previous.Path+" ("+m.retained+")", text)
		right.paragraph("You will lose this rollback copy. Your current version and extra backups stay in place.", warning)
		return
	}
	if m.page == folderInput {
		left.heading("Temporary download folder")
		left.gap()
		input := m.input
		input.SetWidth(max(4, left.width-8))
		left.row(input.View(), accent, surface, false)
		left.gap()
		right.paragraph("Leave this blank to use the system temp folder. Type portable to download beside the updater, or enter a full folder path.", text)
		right.gap()
		right.paragraph("System folder   "+os.TempDir(), accent)
		return
	}
	left.heading("Update options")
	left.gap()
	for i, v := range m.storageRows() {
		left.lines = append(left.lines, choiceRow(v, text, left.width, i == m.cursor))
		left.gap()
	}
	switch m.cursor {
	case 0:
		path := m.draft.Scratch
		if path == "" {
			path = os.TempDir()
		} else if path == "portable" {
			path = filepath.Dir(m.path)
		}
		right.heading("Downloads")
		right.gap()
		right.paragraph(path, accent)
		right.gap()
		right.paragraph("The updater removes downloads when you finish or cancel. It unpacks the new version beside the application.", text)
	case 1:
		right.heading("Rollback")
		right.gap()
		right.paragraph("Save one copy before replacing the app. Restoring it also brings back the settings in that folder.", text)
		right.gap()
		right.paragraph("With this off, the next update removes the old version after it succeeds. Extra backups stay in updater.backups.", muted)
	case 2:
		right.heading("Saved version")
		right.gap()
		right.paragraph(m.original.Instance.Previous.Path, accent)
		right.gap()
		right.paragraph("Free this space if you no longer need to go back. You can check the folder before confirming.", text)
	}
}
