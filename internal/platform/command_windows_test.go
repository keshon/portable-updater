package platform

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestCommandHelper(t *testing.T) {
	mode := os.Getenv("PORTABLE_UPDATER_COMMAND_HELPER")
	if mode == "" {
		return
	}
	ready := os.Getenv("PORTABLE_UPDATER_COMMAND_READY")
	if mode == "child" {
		err := os.WriteFile(ready+".writing", []byte(strconv.Itoa(os.Getpid())), 0600)
		if err == nil {
			err = os.Rename(ready+".writing", ready)
		}
		if err != nil {
			os.Exit(2)
		}
		time.Sleep(2 * time.Second)
		os.WriteFile(ready+".late", []byte("child escaped cancellation"), 0600)
		os.Exit(0)
	}
	if mode == "root" {
		child := exec.Command(os.Args[0], "-test.run=^TestCommandHelper$")
		for _, value := range os.Environ() {
			if !strings.HasPrefix(value, "PORTABLE_UPDATER_COMMAND_HELPER=") {
				child.Env = append(child.Env, value)
			}
		}
		child.Env = append(child.Env, "PORTABLE_UPDATER_COMMAND_HELPER=child")
		child.Stdout, child.Stderr = os.Stdout, os.Stderr
		err := child.Start()
		if err != nil {
			os.Exit(3)
		}
		if os.Getenv("PORTABLE_UPDATER_COMMAND_ROOT_EXIT") == "1" {
			for {
				_, err := os.Stat(ready + ".allow")
				if err == nil {
					os.Exit(0)
				}
				time.Sleep(10 * time.Millisecond)
			}
		}
		child.Wait()
		os.Exit(0)
	}
	if mode == "exit" {
		os.Exit(7)
	}
	if mode == "echo" {
		os.Stdout.WriteString(os.Getenv("PORTABLE_UPDATER_UNICODE") + " " + os.Args[len(os.Args)-1])
		os.Exit(0)
	}
}

func TestCommandWaitsForDescendants(t *testing.T) {
	t.Parallel()
	t.Run("cancellation", func(t *testing.T) { testCommandTree(t, true) })
	t.Run("normal-root-exit", func(t *testing.T) { testCommandTree(t, false) })
}

func testCommandTree(t *testing.T, cancelRoot bool) {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ready := filepath.Join(t.TempDir(), "child ready")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	command := Command{
		Path:        executable,
		Arguments:   []string{"-test.run=^TestCommandHelper$"},
		Directory:   filepath.Dir(ready),
		Environment: append(os.Environ(), "PORTABLE_UPDATER_COMMAND_HELPER=root", "PORTABLE_UPDATER_COMMAND_READY="+ready),
	}
	if !cancelRoot {
		command.Environment = append(command.Environment, "PORTABLE_UPDATER_COMMAND_ROOT_EXIT=1")
	}
	finished := make(chan error, 1)
	go func() { finished <- RunCommand(ctx, command) }()
	// Always join RunCommand, including when helper startup fails.
	joined := false
	defer func() {
		cancel()
		if !joined {
			<-finished
		}
	}()
	var pid int
	for pid == 0 {
		body, readErr := os.ReadFile(ready)
		if readErr == nil {
			pid, err = strconv.Atoi(string(body))
			if err != nil {
				t.Fatal(err)
			}
		}
		if ctx.Err() != nil {
			t.Fatal("child did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	child, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(child)
	if cancelRoot {
		cancel()
	} else {
		err = os.WriteFile(ready+".allow", []byte("exit root"), 0600)
		if err != nil {
			t.Fatal(err)
		}
	}
	err = <-finished
	joined = true
	if (cancelRoot && !errors.Is(err, context.Canceled)) || (!cancelRoot && err != nil) {
		t.Fatalf("cancellation: %v", err)
	}
	status, err := windows.WaitForSingleObject(child, 0)
	if err != nil || status != windows.WAIT_OBJECT_0 {
		t.Fatalf("descendant still running: status=%d, error=%v", status, err)
	}
	_, err = os.Stat(ready + ".late")
	if !os.IsNotExist(err) {
		t.Fatalf("descendant wrote after cancellation: %v", err)
	}
}

func TestCommandOutputArgumentsAndExit(t *testing.T) {
	t.Parallel()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"echo", "exit"} {
		t.Run(mode, func(t *testing.T) {
			var output bytes.Buffer
			command := Command{
				Path:        executable,
				Arguments:   []string{"-test.run=^TestCommandHelper$", "--", `argument with spaces and "quotes"`},
				Directory:   t.TempDir(),
				Environment: append(os.Environ(), "PORTABLE_UPDATER_COMMAND_HELPER="+mode, "PORTABLE_UPDATER_UNICODE=Привет"),
				Output:      &output,
			}
			err := RunCommand(context.Background(), command)
			if mode == "exit" {
				if err == nil || !strings.Contains(err.Error(), "code 7") {
					t.Fatalf("nonzero exit ignored: %v", err)
				}
				return
			}
			if err != nil || output.String() != `Привет argument with spaces and "quotes"` {
				t.Fatalf("output: %q, %v", output.String(), err)
			}
		})
	}
}
