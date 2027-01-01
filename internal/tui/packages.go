package tui

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/keshon/portable-updater/internal/release"
)

func (m *model) archives() []release.Asset {
	var assets []release.Asset
	terms := strings.Fields(strings.ToLower(m.query))
	for _, a := range m.history[m.releaseIndex].Assets {
		if _, err := release.AssetRule(a.Name); err != nil {
			continue
		}
		if slices.ContainsFunc(terms, func(term string) bool { return !strings.Contains(strings.ToLower(a.Name), term) }) {
			continue
		}
		assets = append(assets, a)
	}
	return assets
}
func (m *model) chooseRelease(i int) {
	m.releaseIndex = i
	m.selected = nil
	m.incomplete = false
	m.rules = map[string]string{}
	m.cursor = 0
	m.note = ""
	m.query = ""
	src := m.draft.Rules.Source
	for _, pattern := range append([]string{src.AssetPattern}, src.CompanionPatterns...) {
		if pattern == "" {
			continue
		}
		re, err := regexp.Compile(pattern)
		if err != nil {
			continue
		}
		var hits []string
		for _, asset := range m.history[i].Assets {
			if re.MatchString(asset.Name) {
				hits = append(hits, asset.Name)
			}
		}
		if len(hits) != 1 {
			m.incomplete = true
			m.note = "A rule matched no files or more than one. Press X to choose files again."
			continue
		}
		if slices.Contains(m.selected, hits[0]) {
			m.incomplete = true
			m.note = "Duplicate match. X clears the set."
			continue
		}
		m.selected = append(m.selected, hits[0])
		m.rules[hits[0]] = pattern
	}
}

func (m *model) packageKey(key string) tea.Cmd {
	assets := m.archives()
	if key == "x" {
		m.selected = nil
		m.rules = map[string]string{}
		m.incomplete = false
		m.note = "Selection cleared. Choose the main archive first."
		return nil
	}
	if m.incomplete && (key == "enter" || key == "p" || key == "e" || key == " " || key == "space") {
		m.note = "Incomplete set. Press X to start over or Esc to keep saved rules."
		return nil
	}
	switch key {
	case "e":
		if len(assets) == 0 {
			return nil
		}
		m.asset = assets[m.cursor].Name
		value := displayRule(m.rules[m.asset])
		if value == "" || strings.Contains(value, "*") {
			value = release.Suggest(m.asset, m.history[m.releaseIndex:])
		}
		m.field = 10
		m.show(editing)
		m.input.CursorStart()
		m.input.SetValue(value)
		m.input.CursorEnd()
		return m.input.Focus()
	case "/":
		m.searching = true
		m.input.SetValue(m.query)
		return m.input.Focus()
	case "left":
		if m.releaseIndex > 0 {
			m.chooseRelease(m.releaseIndex - 1)
		}
	case "right":
		if m.releaseIndex+1 < len(m.history) {
			m.chooseRelease(m.releaseIndex + 1)
		}
	case " ", "space", "p":
		if len(assets) == 0 {
			return nil
		}
		name := assets[m.cursor].Name
		index := slices.Index(m.selected, name)
		if key == "p" {
			if index != 0 {
				m.selected = []string{name}
				m.note = "Main file changed. Press Space to add extra downloads, then check Required files (8)."
			}
		} else if index == 0 {
			m.note = "Use P to replace the main archive or X to clear all."
		} else if index > 0 {
			m.selected = slices.Delete(m.selected, index, index+1)
		} else {
			m.selected = append(m.selected, name)
		}
	case "enter":
		if len(m.selected) == 0 || len(m.selected) > 5 {
			m.note = "Choose the main file and up to four extra downloads."
			return nil
		}
		src := m.draft.Rules.Source
		src.CompanionPatterns = nil
		for i, name := range m.selected {
			suggestion := release.Suggest(name, m.history[m.releaseIndex:])
			rule := m.rules[name]
			var err error
			if rule == "" {
				rule, err = release.AssetRule(suggestion)
			}
			if err != nil {
				m.note = err.Error()
				return nil
			}
			if i == 0 {
				src.AssetPattern = rule
			} else {
				src.CompanionPatterns = append(src.CompanionPatterns, rule)
			}
		}
		matches := 0
		for _, r := range m.history {
			if uniqueMatch(r, src) {
				matches++
			}
		}
		if !uniqueMatch(m.history[m.releaseIndex], src) {
			m.note = "Each rule must select exactly one file. Two rules cannot select the same file."
			return nil
		}
		if !uniqueMatch(m.history[0], src) {
			m.note = "These rules do not match " + m.history[0].Tag + ". Select files from the current release."
			return nil
		}
		old := m.draft.Rules.Source
		if old.AssetPattern != src.AssetPattern || !slices.Equal(old.CompanionPatterns, src.CompanionPatterns) {
			m.draft.Rules.Source = src
			m.draft.StrictLatest = true
		}
		m.show(settings)
		m.cursor = 3
		m.note = fmt.Sprintf("Your selection matches %d of %d recent releases. Check Required files (8).", matches, len(m.history))
	}
	return nil
}
func uniqueMatch(r release.Release, src release.Source) bool {
	seen := map[string]bool{}
	for _, pattern := range append([]string{src.AssetPattern}, src.CompanionPatterns...) {
		re, err := regexp.Compile(pattern)
		if err != nil {
			return false
		}
		name := ""
		for _, a := range r.Assets {
			if !re.MatchString(a.Name) {
				continue
			}
			if name != "" {
				return false
			}
			name = strings.ToLower(a.Name)
		}
		if name == "" || seen[name] {
			return false
		}
		seen[name] = true
	}
	return true
}

func (m *model) commitRule(value string) {
	rule, err := release.AssetRule(value)
	if err != nil {
		m.note = err.Error()
		return
	}
	re, err := regexp.Compile(rule)
	if err != nil || !re.MatchString(m.asset) {
		m.note = "Rule must match the highlighted archive."
		return
	}
	if !slices.Contains(m.selected, m.asset) {
		m.selected = append(m.selected, m.asset)
	}
	m.rules[m.asset] = rule
	m.field = 3
	m.show(packages)
	m.cursor = max(0, slices.IndexFunc(m.archives(), func(a release.Asset) bool { return a.Name == m.asset }))
}
