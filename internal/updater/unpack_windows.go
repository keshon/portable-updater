package updater

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/keshon/portable-updater/internal/platform"
)

// Execute only the verified release asset; adapter arguments are passed without a shell.
func runExecutableUnpack(ctx context.Context, source, destination, temporary string, arguments []string, output io.Writer) error {
	command := platform.Command{Path: source, Arguments: arguments, Directory: filepath.Dir(destination), Output: output}
	for _, value := range os.Environ() {
		key, _, _ := strings.Cut(value, "=")
		if !strings.EqualFold(key, "TEMP") && !strings.EqualFold(key, "TMP") && !strings.EqualFold(key, "UPDATER_GITHUB_TOKEN") {
			command.Environment = append(command.Environment, value)
		}
	}
	command.Environment = append(command.Environment, "TEMP="+temporary, "TMP="+temporary)
	return platform.RunCommand(ctx, command)
}
