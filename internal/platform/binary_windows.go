package platform

import (
	"debug/pe"
	"errors"
	"fmt"
)

func ValidateBinary(path string) error {
	f, err := pe.Open(path)
	if err != nil {
		return fmt.Errorf("candidate is not a Windows executable: %w", err)
	}
	defer f.Close()
	if f.Machine != pe.IMAGE_FILE_MACHINE_AMD64 {
		return errors.New("candidate is not Windows x64")
	}
	return nil
}
