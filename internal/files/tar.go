package files

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

func extractTarGzip(src, dst string, limit uint64) error {
	input, err := os.Open(src)
	if err != nil {
		return err
	}
	defer input.Close()
	gz, err := gzip.NewReader(input)
	if err != nil {
		return err
	}
	defer gz.Close()

	// Cap metadata and padding too, including PAX records hidden by tar.Reader.
	stream := &io.LimitedReader{R: gz, N: int64(min(limit, 2<<30)) + (64 << 20)}
	tr := tar.NewReader(stream)
	seen := map[string]bool{}
	links := map[string]string{}
	for count := 0; ; count++ {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if count >= 50000 {
			return errors.New("too many archive entries")
		}
		if h.Size < 0 || uint64(h.Size) > limit {
			return errors.New("unpacked package exceeds remaining size limit")
		}
		limit -= uint64(h.Size)
		name := strings.TrimPrefix(h.Name, "./")
		if h.Typeflag == tar.TypeDir && (name == "" || name == ".") {
			continue
		}
		switch h.Typeflag {
		case tar.TypeReg, tar.TypeDir:
			if err = extractFile(dst, name, h.FileInfo().Mode(), func() (io.ReadCloser, error) { return io.NopCloser(tr), nil }, seen); err != nil {
				return err
			}
		case tar.TypeSymlink:
			path, err := Join(dst, name)
			if err != nil {
				return err
			}
			if seen[PathKey(path)] || !libraryLink(path, h.Linkname) {
				return fmt.Errorf("invalid library link: %s", name)
			}
			seen[PathKey(path)] = true
			links[path] = h.Linkname
		default:
			return fmt.Errorf("unsupported tar entry: %s", name)
		}
	}
	// Reading past the tar end marker checks the gzip trailer.
	if _, err = io.Copy(io.Discard, stream); err != nil {
		return err
	}
	if stream.N == 0 {
		return errors.New("tar stream exceeds size limit")
	}

	// No archive writes may traverse a link, including forward references.
	for path, target := range links {
		if err = os.Symlink(target, path); err != nil {
			return err
		}
	}
	for path := range links {
		if _, err = libraryTarget(path); err != nil {
			return err
		}
	}
	return nil
}
