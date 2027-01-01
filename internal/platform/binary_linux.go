package platform

import (
	"debug/elf"
	"errors"
	"os"
)

func ValidateBinary(path string) error {
	f, err := elf.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if f.Machine != elf.EM_X86_64 || f.Class != elf.ELFCLASS64 || (f.Type != elf.ET_EXEC && f.Type != elf.ET_DYN) || f.Entry == 0 {
		return errors.New("expected an x86-64 ELF executable")
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Mode()&0100 == 0 {
		return errors.New("archive entry lacks execute permission")
	}
	return nil
}
