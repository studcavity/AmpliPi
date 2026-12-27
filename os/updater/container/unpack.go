package container

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/studcavity/AmpliPi/os/updater/release"
)

// UnpackOptions tune Unpack.
type UnpackOptions struct {
	// Chown applies the tar owners (needs root). The updater always sets it; tests as an ordinary user clear it.
	Chown bool
	// Metadata is called with {"os","version","architecture"} from the image config before anything is unpacked; it checks them against the release.
	Metadata func(raw []byte) error
}

// ErrUnsafe marks a tar entry that was refused.
var ErrUnsafe = errors.New("unsafe tar entry")

const (
	resolveFlags = unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_MAGICLINKS
	maxMeta      = 1 << 20
)

type blob struct{ off, size int64 }

// indexBlobs lists the regular members of the (uncompressed) OCI archive tar with the offset of their data.
func indexBlobs(f *os.File) (map[string]blob, error) {
	m := map[string]blob{}
	tr := tar.NewReader(f)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return m, nil
		}
		if err != nil {
			return nil, err
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		off, err := f.Seek(0, io.SeekCurrent) // tar.Reader does not buffer: this is where the member's data starts
		if err != nil {
			return nil, err
		}
		m[path.Clean(h.Name)] = blob{off, h.Size}
	}
}

type ociDoc struct {
	Manifests []struct {
		MediaType string `json:"mediaType"`
		Digest    string `json:"digest"`
	} `json:"manifests"`
	Config struct {
		Digest string `json:"digest"`
	} `json:"config"`
	Layers []struct {
		MediaType string `json:"mediaType"`
		Digest    string `json:"digest"`
	} `json:"layers"`
}

// readDoc reads a small JSON member (index.json or a blob named by a "sha256:<hex>" digest) into v.
func readDoc(f *os.File, blobs map[string]blob, name string, v any) error {
	b, ok := blobs[name]
	if !ok {
		return fmt.Errorf("the image has no %s", name)
	}
	if b.size > maxMeta {
		return fmt.Errorf("%s is %d bytes", name, b.size)
	}
	return json.NewDecoder(io.NewSectionReader(f, b.off, b.size)).Decode(v)
}

func blobName(digest string) (string, error) {
	hex, ok := strings.CutPrefix(digest, "sha256:")
	if !ok || hex == "" || strings.Trim(hex, "0123456789abcdef") != "" {
		return "", fmt.Errorf("unsupported digest %q", digest)
	}
	return "blobs/sha256/" + hex, nil
}

// Unpack applies the layers of the verified OCI image archive (the .oci.tar that container/build makes) in order into dest (created,
// must not exist), with whiteouts, after checking the image's os, version and architecture through opts.Metadata. It keeps owners,
// modes, symlinks, hard links, mtimes and xattrs, skips device nodes (LXC populates /dev), and refuses entries whose path is
// absolute or contains "..". It never follows a symlink: every parent directory is opened with openat2
// RESOLVE_BENEATH|RESOLVE_NO_SYMLINKS. The archive is signed, but this is a trust boundary.
func Unpack(v release.VerifiedFile, dest string, opts UnpackOptions) error {
	if v.Path() == "" {
		return errors.New("refusing to unpack: not a verified file")
	}
	f, err := os.Open(v.Path())
	if err != nil {
		return err
	}
	defer f.Close()
	blobs, err := indexBlobs(f)
	if err != nil {
		return err
	}
	var index, manifest ociDoc
	if err := readDoc(f, blobs, "index.json", &index); err != nil {
		return err
	}
	if len(index.Manifests) != 1 {
		return fmt.Errorf("the image index lists %d manifests, not 1", len(index.Manifests))
	}
	name, err := blobName(index.Manifests[0].Digest)
	if err != nil {
		return err
	}
	if err := readDoc(f, blobs, name, &manifest); err != nil {
		return err
	}
	if name, err = blobName(manifest.Config.Digest); err != nil {
		return err
	}
	var cfg struct {
		Architecture string `json:"architecture"`
		Config       struct {
			Labels map[string]string `json:"Labels"`
		} `json:"config"`
	}
	if err := readDoc(f, blobs, name, &cfg); err != nil {
		return err
	}
	if opts.Metadata != nil {
		raw, _ := json.Marshal(map[string]string{"os": cfg.Config.Labels["os"], "version": cfg.Config.Labels["version"], "architecture": cfg.Architecture})
		if err := opts.Metadata(raw); err != nil {
			return err
		}
	}
	if len(manifest.Layers) == 0 {
		return errors.New("the image has no layers")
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
	for _, l := range manifest.Layers {
		if name, err = blobName(l.Digest); err != nil {
			return err
		}
		b, ok := blobs[name]
		if !ok {
			return fmt.Errorf("the image has no layer %s", l.Digest)
		}
		var r io.Reader = bufio.NewReaderSize(io.NewSectionReader(f, b.off, b.size), 1<<20)
		switch {
		case strings.HasSuffix(l.MediaType, "+gzip") || strings.HasSuffix(l.MediaType, ".gzip"):
			if r, err = gzip.NewReader(r); err != nil {
				return err
			}
		case strings.HasSuffix(l.MediaType, ".tar"):
		default:
			return fmt.Errorf("unsupported layer type %q", l.MediaType)
		}
		if err := u.layer(tar.NewReader(r)); err != nil {
			return err
		}
	}
	return u.finishDirs()
}

// layer applies one layer's entries on top of what is already in the destination.
func (u *unpacker) layer(tr *tar.Reader) error {
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		rel, err := layerPath(hdr.Name)
		if err != nil {
			return err
		}
		dir, base := path.Split(rel)
		dir = strings.TrimSuffix(dir, "/")
		switch {
		case base == ".wh..wh..opq": // the directory keeps nothing from the layers below
			err = u.clearDir(dir)
		case strings.HasPrefix(base, ".wh."):
			err = u.remove(path.Join(dir, strings.TrimPrefix(base, ".wh.")))
		default:
			err = u.entry(hdr, rel, tr)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", hdr.Name, err)
		}
	}
}

// layerPath cleans a layer's entry name into a path relative to the root ("" for the root itself).
func layerPath(name string) (string, error) {
	if strings.HasPrefix(name, "/") {
		return "", fmt.Errorf("%w: absolute path %q", ErrUnsafe, name)
	}
	for _, part := range strings.Split(name, "/") {
		if part == ".." {
			return "", fmt.Errorf("%w: %q contains ..", ErrUnsafe, name)
		}
	}
	if clean := path.Clean(name); clean != "." {
		return clean, nil
	}
	return "", nil
}

// forget drops the pending directory attributes of rel and everything below it.
func (u *unpacker) forget(rel string) {
	for k := range u.dirs {
		if k == rel || strings.HasPrefix(k, rel+"/") {
			delete(u.dirs, k)
		}
	}
}

// remove deletes rel (and what is below it) if it exists.
func (u *unpacker) remove(rel string) error {
	pfd, name, err := u.parentOf(rel)
	if err == unix.ENOENT {
		return nil
	}
	if err != nil {
		return err
	}
	defer unix.Close(pfd)
	u.forget(rel)
	return removeAt(pfd, name)
}

// clearDir deletes everything inside rel but keeps rel.
func (u *unpacker) clearDir(rel string) error {
	fd, err := unix.Openat2(u.base, orDot(rel), &unix.OpenHow{Flags: unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC, Resolve: resolveFlags})
	if err == unix.ENOENT {
		return nil
	}
	if err != nil {
		return err
	}
	d := os.NewFile(uintptr(fd), rel)
	defer d.Close()
	names, err := d.Readdirnames(-1)
	if err != nil {
		return err
	}
	for _, n := range names {
		u.forget(path.Join(rel, n))
		if err := removeAt(fd, n); err != nil {
			return err
		}
	}
	return nil
}

func orDot(rel string) string {
	if rel == "" {
		return "."
	}
	return rel
}

// removeAt unlinks name under pfd without following symlinks, emptying a directory first.
func removeAt(pfd int, name string) error {
	err := unix.Unlinkat(pfd, name, 0)
	if err == nil || err == unix.ENOENT {
		return nil
	}
	if err != unix.EISDIR && err != unix.EPERM {
		return err
	}
	fd, err := unix.Openat(pfd, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	d := os.NewFile(uintptr(fd), name)
	names, err := d.Readdirnames(-1)
	if err == nil {
		for _, n := range names {
			if err = removeAt(fd, n); err != nil {
				break
			}
		}
	}
	d.Close()
	if err != nil {
		return err
	}
	return unix.Unlinkat(pfd, name, unix.AT_REMOVEDIR)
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
	if rel == "" { // the root itself: its attributes apply to the destination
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
			// an earlier entry or layer made this a symlink or file: replace it, never chmod through it
			var st unix.Stat_t
			if err := unix.Fstatat(pfd, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
				return err
			}
			if st.Mode&unix.S_IFMT != unix.S_IFDIR {
				u.forget(rel)
				if err := removeAt(pfd, name); err != nil {
					return err
				}
				if err := unix.Mkdirat(pfd, name, 0o700); err != nil {
					return err
				}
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
	if h.Typeflag != tar.TypeChar && h.Typeflag != tar.TypeBlock && h.Typeflag != tar.TypeFifo { // a later layer or entry replaces what is there
		u.forget(rel)
		if err := removeAt(pfd, name); err != nil {
			return err
		}
	}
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
		trel, err := layerPath(h.Linkname)
		if err != nil || trel == "" {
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
