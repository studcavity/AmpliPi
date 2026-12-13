package container

import (
	"archive/tar"
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/ulikunitz/xz"
	"golang.org/x/sys/unix"

	"github.com/studcavity/AmpliPi/os/updater/release"
)

// UnpackOptions tune Unpack.
type UnpackOptions struct {
	// Chown applies the tar owners (needs root). The updater always sets it; tests as an ordinary user clear it.
	Chown bool
	// Metadata is called with the content of metadata.json, which must be the first member; it checks it against the release.
	Metadata func(raw []byte) error
}

// openImage opens the image file (a variable so a test can count the reads).
var openImage = func(path string) (io.ReadCloser, error) { return os.Open(path) }

// ErrUnsafe marks a tar entry that was refused.
var ErrUnsafe = errors.New("unsafe tar entry")

const (
	resolveFlags = unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_MAGICLINKS
	maxMeta      = 1 << 20
)

// Unpack streams the verified image through xz and tar into dest (created, must not exist), taking only entries under rootfs/.
// It keeps owners, modes, symlinks, hard links, mtimes and xattrs, skips device nodes (LXC populates /dev), and refuses entries
// whose path is absolute or contains "..". It never follows a symlink: every parent directory is opened with openat2
// RESOLVE_BENEATH|RESOLVE_NO_SYMLINKS. The tarball is signed, but this is a trust boundary.
func Unpack(v release.VerifiedFile, dest string, opts UnpackOptions) error {
	if v.Path() == "" {
		return errors.New("refusing to unpack: not a verified file")
	}
	f, err := openImage(v.Path())
	if err != nil {
		return err
	}
	defer f.Close()
	xr, err := xz.NewReader(bufio.NewReaderSize(f, 1<<20)) // the xz reader reads its input a byte at a time: unbuffered, that is one syscall per byte
	if err != nil {
		return err
	}
	if err := os.Mkdir(dest, 0o755); err != nil {
		return err
	}
	base, err := unix.Open(dest, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(base)
	u := &unpacker{base: base, chown: opts.Chown, dirs: map[string]*tar.Header{}}
	tr := tar.NewReader(xr)
	first := true
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if first {
			first = false
			if hdr.Name != "metadata.json" {
				return fmt.Errorf("%w: the first member is %q, not metadata.json", ErrUnsafe, hdr.Name)
			}
			raw, err := io.ReadAll(io.LimitReader(tr, maxMeta))
			if err != nil {
				return err
			}
			if opts.Metadata != nil {
				if err := opts.Metadata(raw); err != nil {
					return err
				}
			}
			continue
		}
		rel, ok, err := rootfsPath(hdr.Name)
		if err != nil {
			return err
		}
		if !ok {
			continue // not under rootfs/
		}
		if err := u.entry(hdr, rel, tr); err != nil {
			return fmt.Errorf("%s: %w", hdr.Name, err)
		}
	}
	if first {
		return errors.New("empty image")
	}
	return u.finishDirs()
}

// rootfsPath maps a tar name to a clean path relative to rootfs/ ("" for rootfs itself); ok is false for names outside rootfs/.
func rootfsPath(name string) (rel string, ok bool, err error) {
	if strings.HasPrefix(name, "/") {
		return "", false, fmt.Errorf("%w: absolute path %q", ErrUnsafe, name)
	}
	for _, part := range strings.Split(name, "/") {
		if part == ".." {
			return "", false, fmt.Errorf("%w: %q contains ..", ErrUnsafe, name)
		}
	}
	clean := path.Clean(name)
	switch {
	case clean == "rootfs":
		return "", true, nil
	case strings.HasPrefix(clean, "rootfs/"):
		return strings.TrimPrefix(clean, "rootfs/"), true, nil
	}
	return "", false, nil
}

type unpacker struct {
	base  int
	chown bool
	dirs  map[string]*tar.Header // directories whose mode, owner and time are set last
}

// parent opens the directory that holds rel (creating missing ones as 0700, root-owned until finishDirs) and returns its fd.
func (u *unpacker) parent(rel string) (int, string, error) {
	dir, name := path.Split(rel)
	dir = strings.TrimSuffix(dir, "/")
	if dir != "" {
		cur := ""
		for _, part := range strings.Split(dir, "/") {
			next := path.Join(cur, part)
			if _, ok := u.dirs[next]; !ok {
				if err := u.mkdirAt(next); err != nil {
					return -1, "", err
				}
				u.dirs[next] = nil // an implicit directory: mode is left as created
			}
			cur = next
		}
	}
	fd, err := u.openDir(dir)
	return fd, name, err
}

func (u *unpacker) openDir(rel string) (int, error) {
	if rel == "" {
		return unix.Dup(u.base)
	}
	return unix.Openat2(u.base, rel, &unix.OpenHow{Flags: unix.O_PATH | unix.O_DIRECTORY | unix.O_CLOEXEC, Resolve: resolveFlags})
}

func (u *unpacker) mkdirAt(rel string) error {
	pfd, name, err := u.parentOf(rel)
	if err != nil {
		return err
	}
	defer unix.Close(pfd)
	if err := unix.Mkdirat(pfd, name, 0o755); err != nil && err != unix.EEXIST { // implicit parents: readable until their own entry says otherwise
		return err
	}
	return nil
}

func (u *unpacker) parentOf(rel string) (int, string, error) {
	dir, name := path.Split(rel)
	fd, err := u.openDir(strings.TrimSuffix(dir, "/"))
	return fd, name, err
}

func (u *unpacker) entry(h *tar.Header, rel string, r io.Reader) error {
	if rel == "" { // rootfs/ itself: its attributes apply to the destination
		if h.Typeflag == tar.TypeDir {
			u.dirs[""] = h
		}
		return nil
	}
	if h.Typeflag == tar.TypeDir {
		pfd, name, err := u.parent(rel)
		if err != nil {
			return err
		}
		defer unix.Close(pfd)
		if err := unix.Mkdirat(pfd, name, 0o700); err == unix.EEXIST {
			// an earlier entry made this a symlink or file: chmod in finishDirs would follow the link out of the tree
			var st unix.Stat_t
			if err := unix.Fstatat(pfd, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
				return err
			}
			if st.Mode&unix.S_IFMT != unix.S_IFDIR {
				return fmt.Errorf("%w: directory over a non-directory", ErrUnsafe)
			}
		} else if err != nil {
			return err
		}
		u.dirs[strings.TrimSuffix(rel, "/")] = h
		return nil
	}
	pfd, name, err := u.parent(rel)
	if err != nil {
		return err
	}
	defer unix.Close(pfd)
	switch h.Typeflag {
	case tar.TypeReg:
		fd, err := unix.Openat(pfd, name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
		if err != nil {
			return err
		}
		out := os.NewFile(uintptr(fd), name)
		if _, err := io.Copy(out, r); err != nil {
			out.Close()
			return err
		}
		// no fsync per file: Manager.unpackInstance syncs the whole tree once (syncfs) before the rename
		if err := out.Close(); err != nil {
			return err
		}
	case tar.TypeSymlink:
		if err := unix.Symlinkat(h.Linkname, pfd, name); err != nil {
			return err
		}
	case tar.TypeLink:
		trel, ok, err := rootfsPath(h.Linkname)
		if err != nil || !ok || trel == "" {
			return fmt.Errorf("%w: hard link to %q", ErrUnsafe, h.Linkname)
		}
		tfd, tname, err := u.parentOf(trel)
		if err != nil {
			return err
		}
		defer unix.Close(tfd)
		if err := unix.Linkat(tfd, tname, pfd, name, 0); err != nil {
			return err
		}
		return nil // the link shares the target's attributes
	case tar.TypeChar, tar.TypeBlock, tar.TypeFifo:
		return nil // LXC populates /dev; nothing else needs nodes
	default:
		return fmt.Errorf("%w: type %q", ErrUnsafe, h.Typeflag)
	}
	return u.attributes(pfd, name, h)
}

// attributes sets owner, mode, times and xattrs of an entry without following it.
func (u *unpacker) attributes(pfd int, name string, h *tar.Header) error {
	if u.chown {
		if err := unix.Fchownat(pfd, name, h.Uid, h.Gid, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			return err
		}
	}
	proc := fmt.Sprintf("/proc/self/fd/%d/%s", pfd, name)
	keys := make([]string, 0, len(h.PAXRecords))
	for k := range h.PAXRecords {
		if strings.HasPrefix(k, "SCHILY.xattr.") {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		if err := unix.Lsetxattr(proc, strings.TrimPrefix(k, "SCHILY.xattr."), []byte(h.PAXRecords[k]), 0); err != nil {
			return fmt.Errorf("xattr %s: %w", k, err)
		}
	}
	if h.Typeflag != tar.TypeSymlink { // chmod on a symlink is meaningless; setuid bits are set after chown, as chown clears them
		if err := unix.Fchmodat(pfd, name, modeBits(h), 0); err != nil {
			return err
		}
	}
	ts := []unix.Timespec{unix.NsecToTimespec(h.ModTime.UnixNano()), unix.NsecToTimespec(h.ModTime.UnixNano())}
	if h.ModTime.IsZero() || h.ModTime.Before(time.Unix(0, 0)) {
		return nil
	}
	return unix.UtimesNanoAt(pfd, name, ts, unix.AT_SYMLINK_NOFOLLOW)
}

func modeBits(h *tar.Header) uint32 {
	m := uint32(h.Mode & 0o777)
	if h.Mode&0o4000 != 0 {
		m |= unix.S_ISUID
	}
	if h.Mode&0o2000 != 0 {
		m |= unix.S_ISGID
	}
	if h.Mode&0o1000 != 0 {
		m |= unix.S_ISVTX
	}
	return m
}

// finishDirs sets the attributes of directories, deepest first, so a read-only directory does not block its children.
func (u *unpacker) finishDirs() error {
	rels := make([]string, 0, len(u.dirs))
	for r, h := range u.dirs {
		if h != nil {
			rels = append(rels, r)
		}
	}
	sort.Slice(rels, func(i, j int) bool { return len(rels[i]) > len(rels[j]) })
	for _, rel := range rels {
		h := u.dirs[rel]
		if rel == "" {
			if err := u.dirAttributes(u.base, ".", h); err != nil {
				return err
			}
			continue
		}
		pfd, name, err := u.parentOf(rel)
		if err != nil {
			return err
		}
		err = u.attributes(pfd, name, h)
		unix.Close(pfd)
		if err != nil {
			return err
		}
	}
	return nil
}

func (u *unpacker) dirAttributes(fd int, name string, h *tar.Header) error {
	if u.chown {
		if err := unix.Fchownat(fd, name, h.Uid, h.Gid, 0); err != nil {
			return err
		}
	}
	return unix.Fchmodat(fd, name, modeBits(h), 0)
}
