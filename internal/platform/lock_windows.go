package platform

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

// Directory file IDs identify the same installation through path aliases.
func DirectoryID(path string) (string, error) {
	dir, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer dir.Close()
	var info windows.ByHandleFileInformation
	if err = windows.GetFileInformationByHandle(windows.Handle(dir.Fd()), &info); err != nil {
		return "", err
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return "", fmt.Errorf("expected a directory: %s", path)
	}
	return fmt.Sprintf("%08x-%08x%08x", info.VolumeSerialNumber, info.FileIndexHigh, info.FileIndexLow), nil
}

func LockUpdater(root string) (func(), error) {
	id, err := DirectoryID(root)
	if err != nil {
		return nil, err
	}
	name, err := windows.UTF16PtrFromString("Global\\PortableUpdater-" + id)
	if err != nil {
		return nil, err
	}
	handle, err := windows.CreateMutex(nil, false, name)
	if err != nil {
		if handle != 0 {
			windows.CloseHandle(handle)
		}
		return nil, fmt.Errorf("another updater is running or the installation cannot be locked: %w", err)
	}
	return func() { windows.CloseHandle(handle) }, nil
}
