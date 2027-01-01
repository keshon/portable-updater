package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/keshon/portable-updater/internal/config"
	"github.com/keshon/portable-updater/internal/files"
	"github.com/keshon/portable-updater/internal/release"
	"github.com/keshon/portable-updater/internal/selfupdate"
	"github.com/keshon/portable-updater/internal/updater"
)

func TestLocalSetup(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows application template")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "llama")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err = files.CopyFile(exe, filepath.Join(dir, "llama-server.exe")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"llama-server-impl", "llama", "ggml", "ggml-base", "ggml-cpu-x64", "ggml-cuda", "cublas64_13", "cublasLt64_13", "cudart64_13"} {
		if err = os.WriteFile(filepath.Join(dir, name+".dll"), []byte("fixture"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(root, "updater.json")
	_, draft, err := load(path)
	if err != nil {
		t.Fatal(err)
	}
	m := model{path: path, draft: draft, input: textinput.New(), width: 80, height: 24}
	if draft.Runtime != "llama" || draft.Rules.Source.Repository != "ggml-org/llama.cpp" {
		t.Fatal(draft)
	}
	if m.key("esc") == nil || files.Exists(path) || files.Exists(filepath.Join(root, ".updater")) {
		t.Fatal("cancel wrote settings")
	}
	m.key("s")
	if m.page != menu || m.original == nil || m.changed() || files.Exists(filepath.Join(root, "util")) {
		t.Fatal(m.note)
	}
	m.cursor = 4
	m.key("enter")
	if m.page != storage {
		t.Fatal("missing storage menu")
	}
	m.key("down")
	m.key("enter")
	if !m.original.Instance.KeepPrevious {
		t.Fatal(m.note)
	}
	m.key("up")
	m.key("enter")
	m.input.SetValue("portable")
	m.saveFolder()
	if m.original.Instance.Scratch != "portable" {
		t.Fatal(m.note)
	}
	for _, width := range []int{60, 80, 120} {
		m.width = width
		m.View()
	}
	m.key("esc")
	m.key("s")
	m.draft.Name = "changed"
	other := m
	other.draft.Name = "concurrent edit"
	if err = other.save(); err != nil {
		t.Fatal(err)
	}
	if err = m.save(); err == nil {
		t.Fatal("stale edit accepted")
	}
	if files.Exists(filepath.Join(root, ".updater")) {
		t.Fatal("unexpected service directory")
	}
}

func TestPackageRules(t *testing.T) {
	_, draft, err := load(filepath.Join(t.TempDir(), "updater.json"))
	if err != nil {
		t.Fatal(err)
	}
	m := model{draft: draft, input: textinput.New(), width: 80, height: 24, page: packages}
	pattern := "^app-[0-9.]+[.]zip$"
	m.draft.Rules.Source.AssetPattern = pattern
	m.history = []release.Release{{Assets: []release.Asset{{Name: "app-1.2.zip"}, {Name: "extras-1.2.zip"}}}}
	m.chooseRelease(0)
	m.key("down")
	m.key("e")
	m.View()
	m.commitRule("extras-{version}.zip")
	m.key("enter")
	source := m.draft.Rules.Source
	if m.page != settings || source.AssetPattern != pattern || len(source.CompanionPatterns) != 1 {
		t.Fatal(source, m.note)
	}
	m.show(finished)
	m.key("space")
	if _, cmd := m.Update(closeAfter(0)); cmd != nil || m.page != menu {
		t.Fatal("stale auto-close")
	}
}

func draftModel() *model {
	m := &model{draft: config.Instance{Rules: &config.Adapter{Source: release.Source{Provider: "github", Repository: "owner/project", AssetPattern: "^app[.]zip$", CompanionPatterns: []string{"^cuda[.]zip$"}}}}, input: textinput.New(), width: 80, height: 24}
	m.baseline = m.signature()
	return m
}

func TestIncompleteSelection(t *testing.T) {
	for _, name := range []string{"cuda.zip", "app.zip"} {
		m := draftModel()
		m.show(packages)
		m.history = []release.Release{{Assets: []release.Asset{{Name: name}}}}
		m.chooseRelease(0)
		m.key("enter")
		if m.page != packages || m.signature() != m.baseline {
			t.Fatal("partial match accepted", name)
		}
	}
}

func TestSwitchBuild(t *testing.T) {
	m := draftModel()
	m.history = []release.Release{{Assets: []release.Asset{{Name: "app.zip"}, {Name: "cuda.zip"}, {Name: "cpu.zip"}}}}
	m.show(packages)
	m.chooseRelease(0)
	m.key("enter")
	if m.signature() != m.baseline {
		t.Fatal("browsing changed settings")
	}
	m.show(packages)
	m.chooseRelease(0)
	m.key("end")
	m.key("p")
	m.key("enter")
	if !slices.Equal(m.selected, []string{"cpu.zip"}) || len(m.draft.Rules.Source.CompanionPatterns) != 0 || m.cursor != 3 {
		t.Fatal(m.selected, m.cursor)
	}
	m.key("esc")
	if m.page != discard {
		t.Fatal("draft lost")
	}
}

func TestKeepRoundTrip(t *testing.T) {
	m := draftModel()
	paths := []string{"data;settings"}
	for i := 0; i < 320; i++ {
		paths = append(paths, "save-"+string(rune(0x410+i)))
	}
	m.draft.Rules.Preserve = paths
	m.key("6")
	m.commitField()
	if !slices.Equal(paths, m.draft.Rules.Preserve) {
		t.Fatal(len(m.draft.Rules.Preserve))
	}
}

func TestOperationTransitions(t *testing.T) {
	m := draftModel()
	m.start("releases", "")
	m.cancel()
	m.done(result{err: context.Canceled})
	if m.page != settings || m.cursor != 3 {
		t.Fatal("cancel lost settings")
	}
	m.start("releases", "")
	defer m.cancel()
	for _, r := range "/cpu" {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m.done(result{history: []release.Release{{Assets: []release.Asset{{Name: "cpu.zip"}}}}})
	if !m.searching || m.query != "cpu" {
		t.Fatal(m.query)
	}
	m.operation = "rollback"
	m.next = settings
	m.done(result{err: errors.New("restore failed")})
	if m.page != failed || m.note != "restore failed" {
		t.Fatal(m.note)
	}
}

func TestReviewDetail(t *testing.T) {
	m := draftModel()
	m.show(review)
	m.plan.Changes = []updater.Change{{Path: strings.Repeat("x/", 48) + "file.bin", Effect: "remove", Action: "untracked"}}
	m.key("enter")
	if m.page != details || !strings.Contains(m.View().Content, "file.bin") {
		t.Fatal("full path missing")
	}
	m.key("esc")
	if m.page != review {
		t.Fatal("review lost")
	}
}

func TestOlderArchiveMustMatchCurrentRelease(t *testing.T) {
	m := draftModel()
	m.show(packages)
	m.history = []release.Release{{Tag: "current", Assets: []release.Asset{{Name: "new.zip"}}}, {Tag: "old", Assets: []release.Asset{{Name: "old.zip"}}}}
	m.chooseRelease(1)
	m.key("x")
	m.key("p")
	m.key("enter")
	if m.page != packages || m.signature() != m.baseline || !strings.Contains(m.note, "current") {
		t.Fatal(m.note)
	}
}
func TestInterruptKeepsField(t *testing.T) {
	m := draftModel()
	m.key("9")
	m.input.SetValue("unsaved")
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if cmd != nil || m.page != editing || m.input.Value() != "unsaved" || m.note == "" {
		t.Fatal(m.note)
	}
}

func TestInlineForm(t *testing.T) {
	for _, size := range [][2]int{{120, 30}, {80, 24}, {56, 18}} {
		m := draftModel()
		m.styleInput()
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		m.key("home")
		if m.cursor != 1 {
			t.Fatal("first field")
		}
		m.key("8")
		m.input.SetValue("ggml.dll")
		frame := ansi.Strip(m.View().Content)
		lines := strings.Split(frame, "\n")
		if len(lines) != size[1] || !strings.Contains(frame, "Required files") || !strings.Contains(frame, "ggml.dll") || !strings.Contains(frame, "Executable") || !strings.Contains(frame, "Enter Apply") {
			t.Fatal(frame)
		}
		for _, l := range lines {
			if ansi.StringWidth(l) > size[0] {
				t.Fatal(l)
			}
		}
		m.commitField()
		m.key("end")
		if m.cursor != 0 {
			t.Fatal("last action")
		}
	}
}

func TestFixedFooterAndChannelPicker(t *testing.T) {
	for _, size := range [][2]int{{120, 30}, {100, 26}, {80, 24}, {56, 18}} {
		m := draftModel()
		m.draft.Channel = "stable"
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		check := func(action string) string {
			t.Helper()
			frame := ansi.Strip(m.View().Content)
			lines := strings.Split(frame, "\n")
			if len(lines) != size[1] {
				t.Fatal(frame)
			}
			for _, l := range lines {
				if ansi.StringWidth(l) != size[0] {
					t.Fatalf("%dx%d %q", size[0], size[1], l)
				}
			}
			footer := len(lines) - 1
			if size[1] >= 26 {
				footer--
			}
			if !strings.Contains(lines[footer], action) {
				t.Fatal(frame)
			}
			return frame
		}
		m.key("home")
		if !strings.Contains(check("Esc Back"), "Required files") {
			t.Fatal("hidden field")
		}
		m.key("2")
		m.key("right")
		if !strings.Contains(check("Enter Apply"), "Latest") {
			t.Fatal("no selection")
		}
		m.key("esc")
		if m.cursor != 2 || m.draft.Channel != "stable" {
			t.Fatal("cancel")
		}
		m.key("2")
		m.key("right")
		m.key("enter")
		if m.cursor != 2 || m.draft.Channel != "latest" {
			t.Fatal("apply")
		}
		m.show(menu)
		check("Esc Exit")
		m.show(rollback)
		check("Esc Cancel")
	}
}

func TestProgressAndResults(t *testing.T) {
	for _, size := range [][2]int{{120, 30}, {80, 24}, {56, 18}} {
		m := draftModel()
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		check := func(expected string) {
			t.Helper()
			v := ansi.Strip(m.View().Content)
			lines := strings.Split(v, "\n")
			if len(lines) != size[1] || !strings.Contains(v, expected) {
				t.Fatal(v)
			}
			for _, l := range lines {
				if ansi.StringWidth(l) != size[0] {
					t.Fatalf("invalid width %d %q", ansi.StringWidth(l), l)
				}
			}
		}
		m.start("install", "")
		m.cancel()
		m.Update(updater.Downloading)
		m.Update(transfer{release.Asset{Name: "runtime.zip", Size: 1000}, 650})
		check("65%")
		m.Update(updater.Preparing)
		check("Prepare build")
		m.done(result{plan: updater.Plan{Status: "installed", Release: release.Selection{Tag: "b123"}}})
		check("Update installed")
		m.Update(closeAfter(m.generation))
		check("Closing in 2 s")
		m.key("space")
		if _, cmd := m.Update(closeAfter(m.generation)); cmd != nil {
			t.Fatal("stale timer")
		}
		m.show(rollback)
		check("Go back to the saved version?")
		m.start("rollback", "")
		m.cancel()
		m.Update(updater.Applying)
		check("Restore application folder")
		m.done(result{})
		check("Previous version restored")
		m.operation = "install"
		if cmd := m.done(result{plan: updater.Plan{Status: "installed", Warning: "Receipt failed"}}); cmd != nil {
			t.Fatal("warning closed automatically")
		}
		check("Receipt failed")
	}
}

func TestAlternativeRequiresExplicitChoice(t *testing.T) {
	m := draftModel()
	m.draft.StrictLatest = true
	before := m.signature()
	offer := &release.Alternative{Latest: "b12", Candidate: release.Selection{Tag: "b10"}}
	m.operation = "preview"
	if cmd := m.done(result{err: offer}); cmd != nil || m.page != alternative {
		t.Fatal("unexpected automatic fallback")
	}
	for _, tag := range []string{"b12", "b10"} {
		if !strings.Contains(m.View().Content, tag) {
			t.Fatal("missing release", tag)
		}
	}
	if cmd := m.key("enter"); cmd != nil || m.page != alternative {
		t.Fatal("Enter approved a fallback")
	}
	m.key("esc")
	if m.page != menu || m.pin != nil {
		t.Fatal("cancel kept selection")
	}
	m.done(result{err: offer})
	if m.key("y") == nil || m.page != working || m.operation != "preview" || m.signature() != before {
		t.Fatal("preview not resumed")
	}
	m.cancel()
}

func TestStorageHelp(t *testing.T) {
	for _, size := range [][2]int{{120, 30}, {80, 24}, {56, 18}} {
		m := draftModel()
		m.width, m.height = size[0], size[1]
		m.draft.Name = "llama.cpp"
		m.path = "updater.json"
		for _, tc := range []struct {
			page   screen
			cursor int
			phrase string
		}{
			{menu, 4, "Storage"}, {storage, 0, "Downloads"}, {storage, 1, "Rollback"}, {folderInput, 0, "system temp"},
		} {
			m.show(tc.page)
			m.cursor = tc.cursor
			screen := ansi.Strip(m.View().Content)

			if !strings.Contains(screen, tc.phrase) {
				t.Fatal("missing help", tc.phrase, screen)
			}
			lines := strings.Split(screen, "\n")
			if len(lines) != m.height {
				t.Fatal("height", len(lines))
			}
			for _, line := range lines {
				if ansi.StringWidth(line) != m.width {
					t.Fatal("width", line)
				}
			}
		}
	}
}
func TestDownloadAlignment(t *testing.T) {
	m := draftModel()
	m.draft.Name = "llama.cpp (CUDA 13.5)"
	m.draft.Runtime = "llama"
	m.draft.Channel = "nightly"
	m.draft.Rules.Executable = "llama-server.exe"
	m.draft.Rules.Source.Repository = "ggml-org/llama.cpp"
	m.operation = "install"
	m.show(working)
	m.seconds = 210
	m.phase = updater.Downloading
	first := release.Asset{Name: "llama-b13880-bin-win-cuda-13.5-x64.zip", Size: 231315866}
	second := release.Asset{Name: "cudart-llama-bin-win-cuda-13.5-x64.zip", Size: 426351002}
	m.plan.Release = release.Selection{Tag: "b13880", Asset: first, Companions: []release.Asset{second}}
	m.transfer = transfer{second, 89338675}
	for _, size := range [][2]int{{179, 46}, {120, 30}, {100, 26}, {80, 24}, {56, 18}, {32, 10}} {
		m.width, m.height = size[0], size[1]
		screen := ansi.Strip(m.View().Content)
		if m.width == 179 {
			for _, op := range []string{"install", "preview"} {
				m.operation = op
				v := ansi.Strip(m.View().Content)
				for _, row := range strings.Split(v, "\n") {
					if strings.Contains(row, "File 2 of 2") && !strings.Contains(row, "Release files") {
						t.Fatal(row)
					}
				}
			}
			m.operation = "install"
		}
		rows := strings.Split(screen, "\n")
		if len(rows) != m.height || !strings.Contains(screen, "21%") {
			t.Fatal(screen)
		}
		for _, row := range rows {
			if ansi.StringWidth(row) != m.width {
				t.Fatal(row)
			}
			if strings.Contains(row, "21%") && ansi.StringWidth(strings.Split(row, "%")[0]) != formColumns(m.width)-3 {
				t.Fatal(row)
			}
		}
		if m.width >= 120 && (!strings.Contains(screen, "✓ "+first.Name) || !strings.Contains(screen, "❯ "+second.Name) || !strings.Contains(screen, "File 2 of 2")) {
			t.Fatal(screen)
		}
	}
}
func TestPanelMargins(t *testing.T) {
	m := draftModel()
	m.width, m.height = 120, 30
	m.original = &config.Config{}
	m.draft.Runtime = "llama"
	m.draft.Rules.Source.CompanionPatterns = nil
	for _, page := range []screen{settings, working} {
		m.page = page
		m.cursor = 1
		m.operation = "install"
		m.phase = updater.Downloading
		rows := strings.Split(m.View().Content, "\n")
		left := formColumns(m.width)
		edge := paint(" ", text, surface, false)
		found := false
		for i, row := range rows[3:27] {
			parts := strings.Split(row, paint("│", selection, surface, false))
			if len(parts) != 2 || ansi.StringWidth(parts[0]) != left {
				t.Fatalf("missing divider at %d: %s", i, row)
			}
			content := strings.TrimSpace(ansi.Strip(parts[0]))
			if (i == 0 && content != "") || (i == 1 && content == "") {
				t.Fatal("unexpected top margin", i, content)
			}
			if strings.Contains(content, "❯") {
				found = true
				if !strings.HasPrefix(parts[0], edge) || !strings.HasSuffix(parts[0], edge) {
					t.Fatal("selection touches edge", row)
				}
			}
		}
		if !found {
			t.Fatal("missing cursor")
		}
	}
}
func TestMenuCursorSpacing(t *testing.T) {
	m := draftModel()
	m.show(menu)
	for i, label := range m.rows() {
		m.cursor = i
		screen := ansi.Strip(m.View().Content)
		if !strings.Contains(screen, "  ❯ "+label) || strings.Contains(screen, "❯  ") {
			t.Fatal(screen)
		}
	}
}
func TestModernActionStyles(t *testing.T) {
	for _, width := range []int{32, 52, 80, 120, 179} {
		m := draftModel()
		m.width, m.height = width, 30
		m.original = &config.Config{}
		m.page = settings
		for _, cursor := range []int{7, 0} {
			m.cursor = cursor
			content := m.View().Content
			want := paint(" Save & update ", text, selection, false)
			if cursor == 0 {
				want = paint(" Save & update ", surface, accent, true)
			}
			if !strings.Contains(content, want) {
				t.Fatal("missing filled action", width, cursor, ansi.Strip(content))
			}
			for _, row := range strings.Split(content, "\n") {
				if ansi.StringWidth(row) != width {
					t.Fatal(width, row)
				}
			}
		}
	}
	for width := 8; width < 55; width++ {
		for i := range 3 {
			if ansi.StringWidth(channelButtons(width, i)) > width {
				t.Fatal("channel overflow", width)
			}
		}
	}
}

func TestReviewSummary(t *testing.T) {
	m := draftModel()
	m.show(review)
	m.plan.FirstUpdate = true
	m.plan.Destination = "pcsx2"
	m.plan.Release.Tag = "v2.9.282"
	m.plan.Token = "checked"
	for i := range 51 {
		m.plan.Changes = append(m.plan.Changes, updater.Change{Path: fmt.Sprintf("Qt%d.dll", i), Effect: "replace", Action: "untracked"})
	}
	m.plan.Changes = append(m.plan.Changes, updater.Change{Path: "new.dll", Effect: "add", Action: "add"}, updater.Change{Path: "local.ini", Effect: "remove", Action: "untracked"})
	for _, size := range [][2]int{{32, 10}, {80, 24}, {120, 30}, {179, 46}} {
		m.width, m.height = size[0], size[1]
		screen := ansi.Strip(m.View().Content)
		if !strings.Contains(screen, "local.ini") || strings.Contains(screen, "Qt0.dll") || strings.Contains(screen, "untracked") {
			t.Fatal(screen)
		}
		if m.width >= 100 && (!strings.Contains(screen, "First update") || !strings.Contains(screen, "View all changes (53)") || !strings.Contains(screen, "│")) {
			t.Fatal(screen)
		}
		for _, row := range strings.Split(screen, "\n") {
			if ansi.StringWidth(row) != m.width {
				t.Fatal(row)
			}
		}
	}
	m.key("enter")
	if m.fullPath != "local.ini" {
		t.Fatal(m.fullPath)
	}
	m.key("esc")
	m.key("end")
	m.key("enter")
	if !m.allChanges || len(m.rows()) != 53 {
		t.Fatal("missing full list")
	}
	m.key("down")
	m.key("enter")
	if m.fullPath != "Qt1.dll" {
		t.Fatal(m.fullPath)
	}
	m.key("esc")
	if m.cursor != 1 || !m.allChanges {
		t.Fatal("lost file position")
	}
	m.key("esc")
	if m.cursor != 2 || m.allChanges {
		t.Fatal("lost summary position")
	}
	m.key("up")
	if m.key("enter") == nil || m.page != working || m.operation != "install" {
		t.Fatal("update did not start")
	}
	m.cancel()
}

func TestReviewLocalEdits(t *testing.T) {
	m := draftModel()
	m.plan.Changes = []updater.Change{
		{Path: "normal", Action: "replace", Effect: "replace"},
		{Path: "changed", Action: "modified", Effect: "replace"},
		{Path: "unknown", Action: "untracked", Effect: "replace"},
		{Path: "deleted", Action: "missing", Effect: "add"},
		{Path: "obsolete", Action: "remove", Effect: "remove"},
	}
	files := m.reviewFiles()
	if len(files) != 4 || files[0].Path != "obsolete" || files[1].Path != "changed" {
		t.Fatal(files)
	}
}

func TestReviewButtons(t *testing.T) {
	m := draftModel()
	m.show(review)
	m.plan.Changes = []updater.Change{{Path: "z.dll", Effect: "remove", Action: "untracked"}}
	for _, width := range []int{32, 42, 80, 100, 120, 179} {
		m.width, m.height = width, 10
		m.key("home")
		m.key("down")
		for _, key := range []string{"left", "right", "left"} {
			m.key(key)
			focus := 0
			if key == "right" {
				focus = 1
			}
			if m.cursor != 1+focus {
				t.Fatal(m.cursor)
			}
			row := reviewButtons("View all changes (1)", formColumns(width), focus)
			if !strings.Contains(m.View().Content, row) || ansi.StringWidth(row) != formColumns(width) || !strings.Contains(ansi.Strip(row), " Update now    ") {
				t.Fatal(width, ansi.Strip(row))
			}
		}
	}
}

func TestReviewBottomPadding(t *testing.T) {
	m := draftModel()
	m.show(review)
	for i := range 53 {
		m.plan.Changes = append(m.plan.Changes, updater.Change{Path: fmt.Sprintf("file%d.dll", i), Effect: "remove", Action: "untracked"})
	}
	for _, size := range [][2]int{{120, 30}, {100, 20}, {80, 24}, {32, 10}} {
		m.width, m.height = size[0], size[1]
		for _, all := range []bool{false, true} {
			m.allChanges = all
			m.key("end")
			_, _, help := m.screenText()
			lines := strings.Split(ansi.Strip(m.View().Content), "\n")
			bottom := m.height - len(m.footer(help, m.width)) - 1
			want := ""
			if m.width >= 100 {
				want = "│"
			}
			if strings.TrimSpace(lines[bottom]) != want {
				t.Fatal(size, lines[bottom])
			}
			label := "Update now"
			if all {
				label = "file52.dll"
			}
			if !strings.Contains(lines[bottom-1], label) {
				t.Fatal(size, lines[bottom-1])
			}
		}
	}
}

func TestReviewOutcomes(t *testing.T) {
	m := draftModel()
	m.allChanges = true
	for _, tc := range []struct{ effect, action, label string }{
		{"replace", "replace", "Will be replaced"},
		{"remove", "modified", "Will be removed"},
		{"replace", "modified", "Will be overwritten"},
		{"add", "missing", "Will be restored"},
		{"add", "add", "Will be added"},
	} {
		m.plan.Changes = []updater.Change{{Path: "z.dll", Effect: tc.effect, Action: tc.action}}
		row := m.reviewRows()[0]
		if !strings.HasPrefix(row, tc.label) || strings.Index(row, "z.dll") != 21 {
			t.Fatal(row)
		}
	}
}

func TestSelfUpdateConsent(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows self-update")
	}
	m := draftModel()
	m.self.ctx = t.Context()
	m.show(menu)
	m.cursor = 5
	if m.key("enter") == nil || m.page != selfUpdate || m.selfKey("y") != nil {
		t.Fatal("install allowed while checking")
	}
	m.selfKey("esc")
	offer := selfupdate.Offer{Tag: "v1.2.3", Available: true}
	m.Update(selfResult{offer: offer})
	if m.page != menu || !strings.Contains(ansi.Strip(m.View().Content), "Updater v1.2.3 available") {
		t.Fatal("background check interrupted menu")
	}
	m.key("enter")
	if !strings.Contains(ansi.Strip(m.View().Content), "may be older") || m.selfKey("enter") != nil || m.self.installing {
		t.Fatal("expected explicit consent")
	}
	if m.selfKey("y") == nil || !m.self.installing || m.selfKey("y") != nil {
		t.Fatal("expected a single installation")
	}
	if _, cmd := m.Update(selfResult{err: errors.New("changed archive")}); cmd != nil || m.self.installing || !strings.Contains(m.View().Content, "changed archive") {
		t.Fatal("handoff error lost")
	}
	if m.selfKey("r") == nil {
		t.Fatal("retry missing")
	}
	m.Update(selfResult{offer: offer})
	m.selfKey("y")
	if _, cmd := m.Update(selfResult{}); cmd == nil {
		t.Fatal("old TUI still running after handoff")
	}
}
