// Package tui presents one folder's settings and update lifecycle.
package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/keshon/portable-updater/internal/config"
	"github.com/keshon/portable-updater/internal/release"
	"github.com/keshon/portable-updater/internal/updater"
)

type screen int

const (
	settings screen = iota
	selfUpdate
	alternative
	menu
	storage
	folderInput
	removePrevious
	editing
	channels
	packages
	working
	review
	rollback
	unpack
	discard
	details
	finished
	failed
)

type model struct {
	self                                  selfState
	retained                              string
	downloads                             *updater.ReviewDownloads
	proposal                              *release.Alternative
	pin                                   *release.Selection
	baseline, installed, fullPath         string
	incomplete, canRestore, filterPending bool
	returnCursor                          int
	allChanges                            bool
	fileReason                            string
	path, version                         string
	original                              *config.Config
	draft                                 config.Instance
	page                                  screen
	cursor, width, height, field          int
	input                                 textinput.Model
	note                                  string
	phase                                 updater.Phase
	transfer                              transfer
	started                               time.Time
	seconds, remaining                    int
	history                               []release.Release
	selected                              []string
	rules                                 map[string]string
	asset                                 string
	query                                 string
	releaseIndex                          int
	searching                             bool
	plan                                  updater.Plan
	send                                  func(tea.Msg)
	cancel                                context.CancelFunc
	next                                  screen
	operation                             string
	token                                 string
	startup                               bool
	generation                            int
}

func Run(path, version, start string, in io.Reader, out io.Writer) error {
	c, draft, err := load(path)
	if err != nil {
		return err
	}
	if c != nil && c.Instance.Recovering() {
		_, unlock, err := updater.Open(c)
		if err != nil {
			return err
		}
		unlock()
		c, draft, err = load(path)
		if err != nil {
			return err
		}
	}
	m := &model{downloads: &updater.ReviewDownloads{}, path: path, version: version, original: c, draft: draft, width: 88, height: 26, input: textinput.New()}
	m.styleInput()
	m.input.Prompt = "❯ "
	m.input.CharLimit = 0
	m.baseline = m.signature()
	m.cursor = m.missing()
	m.input.SetWidth(62)
	if start == "menu" && c != nil {
		m.show(menu)
	}
	m.startup = start == "" && c != nil
	p := tea.NewProgram(m, tea.WithInput(in), tea.WithOutput(out))
	m.send = p.Send
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.self.ctx = ctx
	_, err = p.Run()
	return errors.Join(err, m.downloads.Close())
}
func (m *model) Init() tea.Cmd {
	var check tea.Cmd
	if runtime.GOOS == "windows" {
		check = m.checkSelf()
	}
	if m.startup {
		return tea.Batch(check, m.begin("install", ""))
	}
	return check
}
func (m *model) show(page screen) {
	m.page = page
	if page == menu || page == settings {
		m.pin = nil
		m.proposal = nil
	}
	m.resizeInput()
	m.cursor = 0
	m.note = ""
	if page != working && page != review && page != details && page != unpack {
		if err := m.downloads.Close(); err != nil {
			m.page = failed
			m.note = err.Error()
			return
		}
	}
	m.searching = false
	m.input.Blur()
	if page == menu && m.original != nil {
		tag, ok, err := updater.InstallationStatus(m.original)
		m.installed, m.canRestore = tag, ok
		if err != nil {
			m.note = err.Error()
		}
	}
}
func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case selfResult:
		return m, m.selfDone(v)
	case tea.WindowSizeMsg:
		m.width, m.height = v.Width, v.Height
		m.resizeInput()
	case updater.Phase:
		if m.page == working {
			m.phase = v
		}
	case release.Selection:
		if m.page == working {
			m.plan.Release = v
		}
	case transfer:
		if m.page == working {
			m.transfer = v
		}
	case pulse:
		if m.page == working && m.generation == int(v) {
			m.seconds = int(time.Since(m.started).Seconds())
			return m, tick(m.generation)
		}
	case result:
		return m, m.done(v)
	case closeAfter:
		if m.page == finished && m.generation == int(v) && m.remaining > 0 {
			m.remaining--
			if m.remaining > 0 {
				return m, countdown(m.generation)
			}
			return m, tea.Quit
		}
	case tea.KeyPressMsg:
		key := v.String()
		if m.page == selfUpdate {
			return m, m.selfKey(key)
		}
		if m.page == folderInput {
			switch key {
			case "esc", "ctrl+c":
				m.show(storage)
			case "enter":
				m.saveFolder()
			default:
				var cmd tea.Cmd
				m.input, cmd = m.input.Update(msg)
				return m, cmd
			}
			return m, nil
		}
		if m.page == working {
			if m.operation == "rollback" {
				return m, nil
			}
			if m.operation == "releases" && (key == "/" || m.filterPending && key != "esc" && key != "ctrl+c") {
				if !m.filterPending {
					m.filterPending = true
					m.input.SetValue("")
					m.input.Focus()
				} else if key != "enter" {
					m.input, _ = m.input.Update(msg)
				}
				return m, nil
			}
			if key == "esc" || key == "ctrl+c" || key == "s" {
				m.cancel()
				m.note = "Waiting for a safe stopping point…"
				if key == "s" {
					m.next = settings
				}
			}
			return m, nil
		}
		if key == "ctrl+c" {
			if m.page == editing {
				m.note = "Enter applies your edit. Esc discards it."
				return m, nil
			}
			if m.page != discard && m.baseline != "" && m.signature() != m.baseline {
				m.show(discard)
				return m, nil
			}
			return m, tea.Quit
		}
		if m.page == editing || m.searching {
			if key == "esc" {
				if m.field == 10 && m.page == editing {
					m.show(packages)
					m.field = 3
				} else if m.searching {
					m.query = ""
					m.searching = false
					m.input.Blur()
					m.cursor = 0
				} else {
					m.show(settings)
					m.cursor = m.field
				}
				return m, nil
			}
			if key == "enter" {
				if m.searching {
					m.searching = false
					m.input.Blur()
					return m, nil
				}
				m.commitField()
				return m, nil
			}
		} else {
			return m, m.key(key)
		}
	}
	if m.page == editing || m.searching || m.page == folderInput {
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		if m.searching {
			m.query = m.input.Value()
			m.cursor = 0
		}
		return m, cmd
	}
	return m, nil
}

func (m *model) key(key string) tea.Cmd {
	rows := m.rows()
	if m.page == channels {
		if key == "left" {
			key = "up"
		}
		if key == "right" {
			key = "down"
		}
	}
	if m.page == settings && m.moveField(key, len(rows)) {
		return nil
	}
	switch key {
	case "up", "shift+tab":
		m.cursor = max(0, m.cursor-1)
		return nil
	case "down", "tab":
		m.cursor = min(max(0, len(rows)-1), m.cursor+1)
		return nil
	case "home":
		m.cursor = 0
		return nil
	case "end":
		m.cursor = max(0, len(rows)-1)
		return nil
	case "pgdown":
		m.cursor = min(max(0, len(rows)-1), m.cursor+max(1, m.height-12))
		return nil
	case "pgup":
		m.cursor = max(0, m.cursor-max(1, m.height-12))
		return nil
	}
	if key == "esc" {
		switch m.page {
		case menu, finished, failed:
			return tea.Quit
		case removePrevious:
			m.show(storage)
		case review:
			if m.allChanges {
				m.allChanges = false
				m.cursor = len(m.reviewFiles()) + 1
			} else {
				m.show(menu)
			}
		case details:
			m.show(review)
			m.cursor = m.returnCursor
		case packages, channels, discard:
			m.show(settings)
			m.cursor = min(m.field, len(m.rows())-1)
			if m.field == 10 {
				m.field = 3
				m.cursor = 3
			}
		case settings:
			if m.baseline != "" && m.signature() != m.baseline {
				m.show(discard)
				return nil
			}
			return m.leaveSettings()
		default:
			m.show(menu)
		}
		return nil
	}
	switch m.page {
	case storage, removePrevious:
		m.storageKey(key)
	case alternative:
		if key == "y" {
			m.pin = &m.proposal.Candidate
			return m.begin(m.operation, "")
		}
		if key == "s" {
			m.show(settings)
		}
	case discard:
		if key == "y" {
			return m.leaveSettings()
		}
	case settings:
		if len(key) == 1 && key[0] >= '1' && key[0] <= '9' {
			m.cursor = int(key[0] - '0')
			key = "enter"
		}
		if key == "s" || key == "enter" && m.cursor == 0 {
			if field := m.missing(); field != 0 {
				m.cursor = field
				m.note = "Required: " + labels[field-1] + ". Press Enter to edit."
				return nil
			}
			return m.persist(key)
		}
		if key == "enter" {
			return m.edit(m.cursor)
		}
	case editing:
		return nil
	case channels:
		if key == "enter" {
			m.draft.Channel = []string{"stable", "latest", "nightly"}[m.cursor]
			m.show(settings)
			m.cursor = 2
		}
	case packages:
		return m.packageKey(key)
	case rollback:
		if key == "y" {
			return m.begin("rollback", "")
		}
	case unpack:
		if key == "y" {
			return m.start(m.operation, m.token)
		}
	case review:
		return m.reviewKey(key)
	case menu, finished, failed:
		if key == "s" {
			m.show(settings)
			return nil
		}
		if key == "r" {
			m.askRestore()
			return nil
		}
		if key == "q" {
			return tea.Quit
		}
		if m.page != menu {
			if key == "enter" || key == "space" || key == " " {
				m.show(menu)
			}
			return nil
		}
		if key == "enter" {
			switch m.cursor {
			case 0:
				return m.begin("install", "")
			case 1:
				m.show(settings)
			case 2:
				return m.begin("preview", "")
			case 3:
				m.askRestore()
			case 4:
				m.openStorage()
			case 5:
				if runtime.GOOS != "windows" {
					return tea.Quit
				}
				m.show(selfUpdate)
				if !m.self.checking && !m.self.offer.Available {
					return m.checkSelf()
				}
			case 6:
				return tea.Quit
			}
		}
	}
	return nil
}

func (m *model) persist(key string) tea.Cmd {
	if err := m.save(); err != nil {
		m.show(settings)
		m.note = err.Error()
		return nil
	}
	m.baseline = m.signature()
	if key == "s" {
		m.show(menu)
		m.note = "Settings saved"
		return nil
	}
	return m.begin("install", "")
}

func (m *model) edit(field int) tea.Cmd {
	m.field = field
	switch field {
	case 2:
		m.show(channels)
		for i, c := range []string{"stable", "latest", "nightly"} {
			if c == m.draft.Channel {
				m.cursor = i
			}
		}
		return nil
	case 3:
		if m.draft.Rules.Source.Provider == "github" && m.draft.Rules.Source.Repository == "" {
			m.cursor = 1
			m.note = "Enter a repository first (1)."
			return nil
		}
		if m.draft.Rules.Source.Provider != "github" || m.draft.Rules.Package == "executable-unpack" {
			m.note = "The publisher provides this download directly. There are no archives to choose here."
			return nil
		}
		return m.start("releases", "")
	}
	if field == 1 && m.draft.Rules.Source.Provider != "github" {
		m.note = "This app checks the publisher’s release service directly."
		return nil
	}
	value := m.values()[field-1]
	m.show(editing)
	m.input.SetValue(value)
	m.input.CursorEnd()
	return m.input.Focus()
}

func (m *model) commitField() {
	value := strings.TrimSpace(m.input.Value())
	paths := []string{}
	for _, s := range strings.Split(value, "|") {
		if v := strings.TrimSpace(s); v != "" {
			paths = append(paths, filepath.ToSlash(v))
		}
	}
	d := &m.draft
	switch m.field {
	case 10:
		m.commitRule(value)
		return
	case 1:
		repo, err := release.Repository(strings.TrimSuffix(strings.TrimSuffix(value, "/"), "/releases"))
		if err != nil {
			m.note = err.Error()
			return
		}
		if repo != d.Rules.Source.Repository {
			if d.Rules.Package == "executable-unpack" {
				m.note = "This download runs a program to unpack the release. You can only use it with the original repository."
				return
			}
			d.Rules.Source.Repository = repo
			d.Rules.Source.AssetPattern = ""
			d.Rules.Source.CompanionPatterns = nil
		}
	case 4:
		d.Runtime = filepath.ToSlash(value)
	case 5:
		d.Rules.Executable = filepath.ToSlash(value)
	case 6:
		d.Rules.Preserve = append([]string{}, paths...)
	case 7:
		d.Saves = append([]string{}, paths...)
	case 8:
		d.Rules.RequiredPackage = append([]string{}, paths...)
	case 9:
		d.Name = value
	}
	m.show(settings)
	m.cursor = m.field
}

func (m *model) values() []string {
	a := m.draft.Rules
	source := a.Source.Repository
	if a.Source.Provider != "github" {
		source = strings.TrimSpace(a.Source.Provider + "  " + source)
	}
	count := len(a.Source.CompanionPatterns)
	if a.Source.AssetPattern != "" {
		count++
	}
	selection := fmt.Sprintf("%d selected", count)
	if a.Source.Provider != "github" {
		selection = "From publisher"
	}
	return []string{source, m.draft.Channel, selection, m.draft.Runtime, a.Executable, strings.Join(a.Preserve, " | "), strings.Join(m.draft.Saves, " | "), strings.Join(a.RequiredPackage, " | "), m.draft.Name}
}

func (m *model) askRestore() {
	if m.original == nil {
		return
	}
	tag, ok, err := updater.InstallationStatus(m.original)
	if err != nil {
		m.show(failed)
		m.note = err.Error()
		return
	}
	if !ok {
		m.show(menu)
		m.note = "No copy to restore. Turn on Keep previous version in Storage before updating."
		return
	}
	m.installed, m.canRestore = tag, ok
	m.show(rollback)
}
