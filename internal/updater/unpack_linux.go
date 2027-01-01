package updater

import (
	"context"
	"errors"
	"io"
)

func runExecutableUnpack(context.Context, string, string, string, []string, io.Writer) error {
	return errors.New("Windows executable packages cannot run on Linux")
}
