package platform

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Command describes a child whose lifetime includes all of its descendants.
type Command struct {
	Path        string
	Arguments   []string
	Directory   string
	Environment []string
	Output      io.Writer
}

// RunCommand assigns the child to a kill-on-close job at creation time. It
// terminates and waits for remaining descendants before returning, even when
// the root process exits successfully. The job is not an OS sandbox.
func RunCommand(ctx context.Context, command Command) (result error) {
	err := ctx.Err()
	if err != nil {
		return err
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return err
	}
	defer func() {
		if job != 0 {
			windows.CloseHandle(job)
		}
	}()
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	_, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits)))
	if err != nil {
		return err
	}
	attributes, err := windows.NewProcThreadAttributeList(2)
	if err != nil {
		return err
	}
	defer attributes.Delete()
	// PROC_THREAD_ATTRIBUTE_JOB_LIST admits the process before any of its code runs.
	const jobList = 0x0002000d
	err = attributes.Update(jobList, unsafe.Pointer(&job), unsafe.Sizeof(job))
	if err != nil {
		return fmt.Errorf("assigning unpacker job at creation: %w", err)
	}

	reader, writer, err := os.Pipe()
	if err != nil {
		return err
	}
	defer reader.Close()
	defer writer.Close()
	input, err := os.Open(os.DevNull)
	if err != nil {
		return err
	}
	defer input.Close()
	var handles [2]windows.Handle
	for i, file := range []*os.File{input, writer} {
		err = windows.DuplicateHandle(windows.CurrentProcess(), windows.Handle(file.Fd()), windows.CurrentProcess(), &handles[i], 0, true, windows.DUPLICATE_SAME_ACCESS)
		if err != nil {
			return err
		}
		defer func(index int) {
			if handles[index] != 0 {
				windows.CloseHandle(handles[index])
			}
		}(i)
	}
	err = attributes.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&handles[0]), unsafe.Sizeof(handles))
	if err != nil {
		return err
	}
	startup := windows.StartupInfoEx{}
	startup.Cb = uint32(unsafe.Sizeof(startup))
	startup.Flags = windows.STARTF_USESTDHANDLES | windows.STARTF_USESHOWWINDOW
	startup.StdInput, startup.StdOutput, startup.StdErr = handles[0], handles[1], handles[1]
	startup.ProcThreadAttributeList = attributes.List()
	path, err := windows.UTF16PtrFromString(command.Path)
	if err != nil {
		return err
	}
	arguments := []string{syscall.EscapeArg(command.Path)}
	for _, argument := range command.Arguments {
		arguments = append(arguments, syscall.EscapeArg(argument))
	}
	line, err := windows.UTF16PtrFromString(strings.Join(arguments, " "))
	if err != nil {
		return err
	}
	directory, err := windows.UTF16PtrFromString(command.Directory)
	if err != nil {
		return err
	}
	environment := append([]string(nil), command.Environment...)
	if command.Environment == nil {
		environment = os.Environ()
	}
	sort.Slice(environment, func(i, j int) bool { return strings.ToUpper(environment[i]) < strings.ToUpper(environment[j]) })
	block, err := windowsEnvironment(environment)
	if err != nil {
		return err
	}
	var process windows.ProcessInformation
	flags := uint32(windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_NO_WINDOW)
	err = windows.CreateProcess(path, line, nil, nil, true, flags, &block[0], directory, &startup.StartupInfo, &process)
	runtime.KeepAlive(attributes)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(process.Process)
	defer windows.CloseHandle(process.Thread)
	// The child owns the only remaining write handles, so its tree controls EOF.
	windows.CloseHandle(handles[1])
	handles[1] = 0
	writer.Close()
	output := command.Output
	if output == nil {
		output = io.Discard
	}
	copied := make(chan error, 1)
	go func() {
		_, copyErr := io.Copy(output, reader)
		if copyErr != nil {
			// A failed log writer must not leave the child's output pipe blocked.
			io.Copy(io.Discard, reader)
		}
		copied <- copyErr
	}()
	waited := make(chan error, 1)
	go func() {
		_, waitErr := windows.WaitForSingleObject(process.Process, windows.INFINITE)
		waited <- waitErr
	}()
	select {
	case result = <-waited:
	case <-ctx.Done():
		result = ctx.Err()
		members, memberErr := jobProcesses(job)
		result = errors.Join(result, memberErr)
		// Closing the job is also a final kill fallback if termination reports an error.
		err = windows.TerminateJobObject(job, 1)
		if err != nil {
			result = errors.Join(result, err)
			windows.CloseHandle(job)
			job = 0
		}
		result = errors.Join(result, <-waited)
		result = errors.Join(result, waitProcesses(members))
	}
	var exitCode uint32
	err = windows.GetExitCodeProcess(process.Process, &exitCode)
	result = errors.Join(result, err)
	if exitCode != 0 && result == nil {
		result = fmt.Errorf("unpacker exited with code %d", exitCode)
	}
	if job != 0 {
		members, memberErr := jobProcesses(job)
		result = errors.Join(result, memberErr)
		err = windows.TerminateJobObject(job, 1)
		result = errors.Join(result, err)
		result = errors.Join(result, waitJobEmpty(job))
		result = errors.Join(result, waitProcesses(members))
	}
	result = errors.Join(result, <-copied)
	return result
}

func jobProcesses(job windows.Handle) ([]windows.Handle, error) {
	for count := 16; ; count *= 2 {
		// Two DWORD counts precede the pointer-sized process identifiers.
		buffer := make([]uintptr, count+1)
		err := windows.QueryInformationJobObject(job, windows.JobObjectBasicProcessIdList, uintptr(unsafe.Pointer(&buffer[0])), uint32(len(buffer))*uint32(unsafe.Sizeof(buffer[0])), nil)
		if errors.Is(err, windows.ERROR_MORE_DATA) {
			continue
		}
		if err != nil {
			return nil, err
		}
		numbers := (*[2]uint32)(unsafe.Pointer(&buffer[0]))
		var handles []windows.Handle
		for _, pid := range buffer[1 : 1+int(numbers[1])] {
			handle, openErr := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
			if errors.Is(openErr, windows.ERROR_INVALID_PARAMETER) {
				continue // The process exited between enumeration and opening it.
			}
			if openErr != nil {
				for _, opened := range handles {
					windows.CloseHandle(opened)
				}
				return nil, openErr
			}
			handles = append(handles, handle)
		}
		return handles, nil
	}
}

func waitProcesses(handles []windows.Handle) error {
	var result error
	for _, handle := range handles {
		_, err := windows.WaitForSingleObject(handle, windows.INFINITE)
		result = errors.Join(result, err, windows.CloseHandle(handle))
	}
	return result
}

func windowsEnvironment(values []string) ([]uint16, error) {
	for _, value := range values {
		if strings.ContainsRune(value, 0) {
			return nil, errors.New("environment contains NUL")
		}
	}
	block := utf16.Encode([]rune(strings.Join(values, "\x00") + "\x00\x00"))
	return block, nil
}

func waitJobEmpty(job windows.Handle) error {
	// JOBOBJECT_BASIC_ACCOUNTING_INFORMATION has four LARGE_INTEGER and four DWORD fields.
	var accounting struct {
		Times      [4]int64
		Faults     uint32
		Total      uint32
		Active     uint32
		Terminated uint32
	}
	for {
		err := windows.QueryInformationJobObject(job, windows.JobObjectBasicAccountingInformation, uintptr(unsafe.Pointer(&accounting)), uint32(unsafe.Sizeof(accounting)), nil)
		if err != nil {
			return err
		}
		if accounting.Active == 0 {
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
}
