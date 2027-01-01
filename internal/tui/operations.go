package tui

import (
	"context"
	"errors"
	"io"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/keshon/portable-updater/internal/config"
	"github.com/keshon/portable-updater/internal/release"
	"github.com/keshon/portable-updater/internal/updater"
)

type result struct {
	history []release.Release
	plan    updater.Plan
	err     error
}
type transfer struct {
	asset release.Asset
	bytes int64
}
type closeAfter int
type pulse int

func tick(generation int) tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return pulse(generation) })
}

func (m *model) begin(op, token string) tea.Cmd {
	if m.draft.Rules.Package == "executable-unpack" && op != "rollback" {
		m.operation, m.token = op, token
		m.show(unpack)
		return nil
	}
	return m.start(op, token)
}

func (m *model) start(op, token string) tea.Cmd {
	m.generation++
	m.operation = op
	m.next = menu
	m.filterPending = false
	if op == "releases" {
		m.next = settings
	}
	m.show(working)
	m.phase = ""
	pin := m.pin
	m.pin = nil
	if token != "" && m.plan.Release.Tag != "" {
		reviewed := m.plan.Release
		pin = &reviewed
	}
	m.plan = updater.Plan{}
	m.transfer = transfer{}
	m.started = time.Now()
	m.seconds = 0
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	m.cancel = cancel
	c, send := m.original, m.send
	repo, channel := m.draft.Rules.Source.Repository, m.draft.Channel
	run := func() tea.Msg {
		defer cancel()
		if op == "releases" {
			provider := release.GitHubProvider{}
			history, err := provider.History(ctx, repo, channel)
			return result{history: history, err: err}
		}
		plan, err := execute(ctx, c, op, token, send, pin, m.downloads)
		return result{plan: plan, err: err}
	}
	if op == "releases" {
		return run
	}
	return tea.Batch(run, tick(m.generation))
}

func execute(ctx context.Context, c *config.Config, op, token string, send func(tea.Msg), pin *release.Selection, downloads *updater.ReviewDownloads) (updater.Plan, error) {
	var empty updater.Plan
	if c == nil {
		return empty, errors.New("save settings first")
	}
	engine, unlock, err := updater.Open(c)
	if err != nil {
		return empty, err
	}
	defer unlock()
	engine.SetOutput(io.Discard)
	report := func(phase updater.Phase) { send(phase) }
	if op == "rollback" {
		err = engine.RestoreWithProgress(io.Discard, report)
		return empty, err
	}
	var last time.Time
	request := updater.Request{Downloads: downloads, Interactive: true, Pinned: pin, Mode: updater.Mode(op), Approval: token, AllowUnpack: true, Progress: report,
		Selected: func(r release.Selection) { send(r) },
		Transfer: func(a release.Asset, n int64) {
			if n == 0 || n == a.Size || time.Since(last) >= 100*time.Millisecond {
				send(transfer{a, n})
				last = time.Now()
			}
		}}
	return engine.Run(ctx, io.Discard, request)
}

func (m *model) done(r result) tea.Cmd {
	m.cancel = nil
	if m.original != nil && m.operation != "releases" && m.path != "" {
		if c, d, err := load(m.path); err == nil && c != nil {
			m.original, m.draft = c, d
			m.baseline = m.signature()
		} else if r.err == nil {
			if err == nil {
				err = errors.New("updater.json was removed during the operation")
			}
			r.err = err
		}
	}
	reviewReady := r.plan.Token != "" && (r.err == nil && m.operation == "preview" || r.err == updater.ErrReview)
	if !reviewReady {
		if err := m.downloads.Close(); err != nil {
			m.show(failed)
			m.note = "Could not remove temporary downloads. " + err.Error()
			return nil
		}
	}
	if errors.Is(r.err, context.Canceled) {
		m.show(m.next)
		if m.operation == "releases" {
			m.cursor = 3
		}
		m.note = "Operation stopped"
		return nil
	}
	if m.operation == "releases" {
		if r.err == nil && len(r.history) == 0 {
			r.err = errors.New("No releases found for this channel.")
		}
		if r.err != nil {
			m.show(settings)
			m.cursor = 3
			m.note = r.err.Error()
			return nil
		}
		m.history = r.history
		m.show(packages)
		m.chooseRelease(0)
		if m.filterPending {
			m.searching = true
			m.query = m.input.Value()
			m.input.Focus()
			m.filterPending = false
		}
		return nil
	}
	if errors.As(r.err, &m.proposal) {
		m.plan.Release = m.proposal.Candidate
		m.show(alternative)
		return nil
	}
	m.plan = r.plan
	m.seconds = int(time.Since(m.started).Seconds())
	if m.started.IsZero() {
		m.seconds = 0
	}
	if reviewReady {
		m.allChanges = false
		m.show(review)
		return nil
	}
	if r.err != nil {
		m.show(failed)
		m.note = r.err.Error()
		return nil
	}
	if m.next == settings {
		m.show(settings)
		m.note = "Operation completed: " + r.plan.Status
		return nil
	}
	m.show(finished)
	m.remaining = 3
	if m.original != nil {
		_, ok, err := updater.InstallationStatus(m.original)
		m.canRestore = ok
		if err != nil {
			m.note = err.Error()
		}
	}
	if r.plan.Warning != "" {
		m.note = r.plan.Warning
	}
	if m.note != "" {
		m.remaining = 0
		return nil
	}
	return countdown(m.generation)
}
func countdown(generation int) tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return closeAfter(generation) })
}
