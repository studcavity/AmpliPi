package osupdate

import (
	"archive/tar"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"

	"github.com/studcavity/AmpliPi/os/updater/release"
)

// Archive is what a first pass over a slot archive (amplipi-os-<v>-<arch>-slot.tar) found. The archive was signature-checked as a
// whole (release.VerifiedFile) before this runs; MANIFEST.sha256 is what the written files are checked against afterwards.
type Archive struct {
	Version  string
	Manifest string            // MANIFEST.sha256 text, kept in the state
	Sums     map[string]string // path to SHA-256 hex
	Size     map[string]int64  // member path to size
}

const (
	rootName     = "rootfs.squashfs"
	maxSmallFile = 1 << 20
)

// goodName accepts only the members a slot archive has: rootfs.squashfs, VERSION, MANIFEST.sha256 and files under boot/.
func goodName(name string) bool {
	if name != path.Clean(name) || strings.HasPrefix(name, "/") || strings.Contains(name, "..") {
		return false
	}
	return name == rootName || name == "VERSION" || name == "MANIFEST.sha256" || name == "boot" || strings.HasPrefix(name, "boot/")
}

// Scan reads the archive's headers (the tar is seekable, so file data is skipped) plus VERSION and MANIFEST.sha256, which come last
// in the tar. Anything but regular files and directories is refused.
func Scan(file string) (*Archive, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	a := &Archive{Size: map[string]int64{}}
	tr := tar.NewReader(f)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		name := strings.TrimSuffix(h.Name, "/")
		if !goodName(name) || (h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeDir) {
			return nil, fmt.Errorf("%s: unexpected member %q (type %q)", file, h.Name, h.Typeflag)
		}
		if h.Typeflag == tar.TypeDir {
			continue
		}
		if _, dup := a.Size[name]; dup {
			return nil, fmt.Errorf("%s: %s appears twice", file, name)
		}
		a.Size[name] = h.Size
		if name == "VERSION" || name == "MANIFEST.sha256" {
			if h.Size > maxSmallFile {
				return nil, fmt.Errorf("%s: %s is too large", file, name)
			}
			b, err := io.ReadAll(tr)
			if err != nil {
				return nil, err
			}
			if name == "VERSION" {
				a.Version = strings.TrimSpace(string(b))
			} else {
				a.Manifest = string(b)
			}
		}
	}
	if a.Version == "" || a.Manifest == "" || a.Size[rootName] == 0 {
		return nil, fmt.Errorf("%s: missing VERSION, MANIFEST.sha256 or %s", file, rootName)
	}
	a.Sums = release.ParseSums(a.Manifest)
	if len(a.Sums) == 0 || strings.Count(strings.TrimSpace(a.Manifest), "\n")+1 != len(a.Sums) {
		return nil, fmt.Errorf("%s: MANIFEST.sha256 has lines that are not 'sha256  path'", file)
	}
	// every file but the manifest is listed and every listed file is there: the manifest is the whole truth about the slot
	for name := range a.Size {
		if name == "MANIFEST.sha256" {
			continue
		}
		if a.Sums[name] == "" {
			return nil, fmt.Errorf("%s: %s is not in MANIFEST.sha256", file, name)
		}
	}
	for name := range a.Sums {
		if _, ok := a.Size[name]; !ok {
			return nil, fmt.Errorf("%s: MANIFEST.sha256 lists %s, which is not in the archive", file, name)
		}
	}
	return a, nil
}

// Walk calls fn for every regular member in archive order with a reader of its data.
func Walk(file string, fn func(name string, size int64, r io.Reader) error) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	tr := tar.NewReader(f)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		if err := fn(strings.TrimSuffix(h.Name, "/"), h.Size, tr); err != nil {
			return err
		}
	}
}
