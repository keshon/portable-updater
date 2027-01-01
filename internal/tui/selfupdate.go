package tui

import (
	"context"
	"fmt"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/keshon/portable-updater/internal/selfupdate"
)

type selfState struct {
	restart              func() error
	ctx                  context.Context
	checking, installing bool
	offer                selfupdate.Offer
	err                  error
}

type selfResult struct {
	restart func() error
	offer   selfupdate.Offer
	err     error
}

func (m *model) checkSelf() tea.Cmd {
	m.self.checking = true
	m.self.err = nil
	parent, version := m.self.ctx, m.version
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, 12*time.Second)
		defer cancel()
		offer, err := selfupdate.Check(ctx, version)
		return selfResult{offer: offer, err: err}
	}
}

func (m *model) selfDone(v selfResult) tea.Cmd {
	if m.self.installing && v.err == nil {
		m.self.restart = v.restart
		return tea.Quit
	}
	m.self.checking, m.self.installing = false, false
	m.self.offer, m.self.err = v.offer, v.err
	return nil
}

func (m *model) selfKey(key string) tea.Cmd {
	if m.self.installing {
		return nil
	}
	if key == "esc" || key == "ctrl+c" {
		m.show(menu)
		m.cursor = 5
		return nil
	}
	if m.self.checking {
		return nil
	}
	if key == "r" {
		m.self.offer = selfupdate.Offer{}
		return m.checkSelf()
	}
	if key != "y" || !m.self.offer.Available {
		return nil
	}

	m.self.installing = true
	parent, version, path, offer := m.self.ctx, m.version, m.path, m.self.offer
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, 8*time.Minute)
		defer cancel()
		restart, err := selfupdate.InstallForMenu(ctx, version, path, offer)
		return selfResult{restart: restart, err: err}
	}
}

func (m *model) selfHelp() string {
	switch {
	case m.self.installing:
		return "Please wait"
	case m.self.checking:
		return "Esc Back"
	case m.self.offer.Available:
		return "Y Install and restart   R Check again   Esc Back"
	default:
		return "R Check again   Esc Back"
	}
}

func (m *model) selfPanels(left, right *panel, split bool, room int) {
	s := m.self
	switch {
	case s.checking:
		left.heading("Checking for updates")
	case s.installing:
		left.heading("Installing " + s.offer.Tag)
		left.paragraph("Downloading and verifying the release. The menu will reopen after the update.", text)
	case s.err != nil:
		left.row("Could not update", warning, surface, true)
		left.paragraph(s.err.Error(), text)
	case !s.offer.Available:
		left.heading("Already up to date")
		left.pair("Installed", m.version)
	default:
		left.heading("Update Portable Updater?")
		if room >= 15 {
			left.gap()
		}
		left.pair("Installed", m.version)
		left.pair("Stable", s.offer.Tag)
		if room >= 11 {
			left.pair("Download", fmt.Sprintf("%.1f MiB", float64(s.offer.Size)/(1<<20)))
		}
		if room >= 15 {
			left.gap()
		}
		if !s.offer.StableCurrent {
			left.paragraph("The stable release may be older than this build.", warning)
		}
	}
	if !split {
		right = left
		right.gap()
	}
	right.heading("This copy only")
	if room >= 15 {
		right.gap()
	}
	exe, err := os.Executable()
	if err == nil {
		right.paragraph(exe, text)
	}
	right.gap()
	right.paragraph("Your application, settings and other copies of Portable Updater stay unchanged.", muted)
	right.gap()
	right.heading("Release source")
	right.paragraph("github.com/keshon/portable-updater", text)
}
