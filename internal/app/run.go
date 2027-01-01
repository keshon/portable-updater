package app

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/keshon/portable-updater/internal/config"
	"github.com/keshon/portable-updater/internal/selfupdate"
	"github.com/keshon/portable-updater/internal/tui"
	"github.com/keshon/portable-updater/internal/updater"
)

var Version = "dev"

func Run(args []string, stdout, stderr io.Writer) error {
	if len(args) == 4 && args[0] == "--internal-self-update" && args[2] == "--menu" {
		helper, err := os.Executable()
		if err != nil {
			return err
		}
		if err = selfupdate.Apply(args[1], stdout); err != nil {
			return err
		}
		target := filepath.Join(filepath.Dir(filepath.Dir(helper)), "updater.exe")
		menu := exec.Command(target, "--menu", "--manifest", args[3])
		menu.Stdin, menu.Stdout, menu.Stderr = os.Stdin, stdout, stderr
		if err = menu.Start(); err != nil {
			return err
		}
		return menu.Process.Release()
	}
	if len(args) == 2 && args[0] == "--internal-self-update" {
		return selfupdate.Apply(args[1], stdout)
	}
	executable, e := os.Executable()
	if e != nil {
		return e
	}
	return run(args, stdout, stderr, executable, os.Stdin)
}

func run(args []string, stdout, stderr io.Writer, executable string, input io.Reader) error {
	flags := flag.NewFlagSet("updater", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dir := filepath.Dir(executable)
	defaultPath := filepath.Join(dir, "updater.json")
	menu := flags.Bool("menu", false, "open the local menu")
	settings := flags.Bool("settings", false, "edit installation settings")
	plain := flags.Bool("non-interactive", false, "disable terminal interaction")
	update := flags.Bool("update", false, "update without opening the menu")
	manifest := flags.String("manifest", defaultPath, "path to updater.json")
	rollback := flags.Bool("rollback", false, "restore previous runtime")
	setupRequested := flags.Bool("setup", false, "configure an existing portable application")
	versionRequested := flags.Bool("version", false, "print updater version")
	selfRequested := flags.Bool("self-update", false, "update this installed copy of Portable Updater")
	estimate := flags.Bool("estimate", false, "show release metadata without downloading")
	preview := flags.Bool("preview", false, "download and compare without installing")
	approve := flags.String("approve", "", "apply only the reviewed plan token")
	unpack := flags.Bool("allow-unpack", false, "allow verified executable unpacking")
	capabilities := flags.Bool("capabilities", false, "print updater capabilities")
	var setupRepo repositorySetup
	flags.StringVar(&setupRepo.url, "github", "", "list release files or create updater.json")
	flags.StringVar(&setupRepo.channel, "channel", "stable", "stable, latest or nightly")
	flags.StringVar(&setupRepo.runtime, "runtime", "", "relative destination")
	flags.StringVar(&setupRepo.entry, "entry", "", "relative application executable")
	flags.StringVar(&setupRepo.subtree, "subtree", "", "archive root")
	flags.Func("asset", "archive name or rule (repeatable)", func(name string) error { setupRepo.assets = append(setupRepo.assets, name); return nil })
	if e := flags.Parse(args); e != nil {
		return e
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("no command is required: run the program directly")
	}
	if *selfRequested {
		conflict := false
		flags.Visit(func(f *flag.Flag) {
			if f.Name != "self-update" {
				conflict = true
			}
		})
		if conflict {
			return fmt.Errorf("--self-update must be used on its own")
		}
	}
	operations := 0
	for _, active := range []bool{*menu, *settings, *update, *estimate, *preview, *approve != "", *capabilities, *setupRequested, *rollback, *versionRequested, setupRepo.url != ""} {
		if active {
			operations++
		}
	}
	if operations > 1 || (*unpack && (*estimate || *rollback || *setupRequested || setupRepo.url != "")) {
		return errors.New("choose only one operation")
	}
	if *capabilities {
		return json.NewEncoder(stdout).Encode(map[string]any{"reader": config.ReaderVersion, "schemas": []int{config.ReaderVersion}, "preview": true})
	}
	if setupRepo.url != "" {
		if setupRepo.channel != "stable" && setupRepo.channel != "latest" && setupRepo.channel != "nightly" {
			return errors.New("invalid channel")
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		return setupRepo.configure(ctx, filepath.Dir(*manifest), stdout)
	}
	invalid := ""
	flags.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "github", "asset", "channel", "entry", "runtime", "subtree":
			invalid = f.Name
		case "approve":
			if *approve == "" {
				invalid = f.Name
			}
		}
	})
	if invalid != "" {
		return fmt.Errorf("invalid --%s argument or missing --github", invalid)
	}
	if *versionRequested {
		fmt.Fprintln(stdout, "Portable Updater", Version)
		return nil
	}
	if *selfRequested {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
		defer cancel()
		return selfupdate.Start(ctx, executable, Version, stdout)
	}
	in, okIn := input.(*os.File)
	out, okOut := stdout.(*os.File)
	terminal := !*plain && okIn && okOut && term.IsTerminal(in.Fd()) && term.IsTerminal(out.Fd())
	if *menu || *settings || terminal && (*setupRequested || len(args) == 0) {
		if !terminal {
			return errors.New("settings and menu require an interactive terminal")
		}
		start := ""
		if *menu {
			start = "menu"
		} else if *settings || *setupRequested {
			start = "settings"
		}
		return tui.Run(*manifest, Version, start, input, stdout)
	}
	if *setupRequested {
		return errors.New("run " + selfupdate.Binary + " --settings in a terminal")
	}
	configuration, e := config.Load(*manifest)
	if e != nil {
		return e
	}
	project, unlock, e := updater.Open(configuration)
	if e != nil {
		return e
	}
	defer unlock()
	project.SetOutput(stdout)
	display := stdout
	fmt.Fprintln(display, "Portable Updater", Version)
	if *rollback {
		e = project.Restore(display)
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
		defer cancel()
		request := updater.Request{Mode: updater.Install, Approval: *approve, AllowUnpack: *unpack}
		if *estimate {
			request.Mode = updater.Estimate
		}
		if *preview {
			request.Mode = updater.Preview
		}
		var plan updater.Plan
		plan, e = project.Run(ctx, display, request)
		if e == nil && (*estimate || *preview) {
			encoder := json.NewEncoder(display)
			encoder.SetIndent("", "  ")
			e = encoder.Encode(plan)
		}
	}
	return e
}
