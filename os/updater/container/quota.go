package container

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Project quotas, through ioctl and quotactl directly (golang.org/x/sys/unix has no wrappers for them).
const (
	fsIocFsgetxattr  = 0x801c581f // FS_IOC_FSGETXATTR
	fsIocFssetxattr  = 0x401c5820 // FS_IOC_FSSETXATTR
	fsXflagProjinher = 0x200      // FS_XFLAG_PROJINHERIT
	prjQuota         = 2          // PRJQUOTA
	qSetquota        = 0x800008   // Q_SETQUOTA
	qifBlimits       = 1          // QIF_BLIMITS
)

type fsxattr struct {
	Xflags, Extsize, Nextents, Projid, Cowextsize uint32
	Pad                                           [8]byte
}

type ifDqblk struct {
	Bhardlimit, Bsoftlimit, Curspace, Ihardlimit, Isoftlimit, Curinodes, Btime, Itime uint64
	Valid                                                                             uint32
}

func getXattr(fd int) (fsxattr, error) {
	var x fsxattr
	_, _, e := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), fsIocFsgetxattr, uintptr(unsafe.Pointer(&x)))
	if e != 0 {
		return x, e
	}
	return x, nil
}

// ProjectID returns the project id of a directory (0 if none or unsupported).
func ProjectID(dir string) uint32 {
	fd, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return 0
	}
	defer unix.Close(fd)
	x, err := getXattr(fd)
	if err != nil {
		return 0
	}
	return x.Projid
}

// SetProjectQuota gives dir a project id with the inherit flag and a hard block limit of limit bytes. The id is the first of 1, 2
// and 3 that none of the other instance directories uses. It fails if the filesystem was not mounted with prjquota.
func SetProjectQuota(dir string, others []string, limit uint64) error {
	used := map[uint32]bool{}
	for _, o := range others {
		used[ProjectID(o)] = true
	}
	var id uint32
	for _, c := range []uint32{1, 2, 3} {
		if !used[c] {
			id = c
			break
		}
	}
	if id == 0 {
		return fmt.Errorf("no free project id")
	}
	fd, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	x, err := getXattr(fd)
	if err != nil {
		return fmt.Errorf("FS_IOC_FSGETXATTR: %w", err)
	}
	x.Projid = id
	x.Xflags |= fsXflagProjinher
	if _, _, e := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), fsIocFssetxattr, uintptr(unsafe.Pointer(&x))); e != 0 {
		return fmt.Errorf("FS_IOC_FSSETXATTR: %w", e)
	}
	dev, err := mountSource(dir)
	if err != nil {
		return err
	}
	devp, err := unix.BytePtrFromString(dev)
	if err != nil {
		return err
	}
	dq := ifDqblk{Bhardlimit: limit / 1024, Valid: qifBlimits}
	cmd := uintptr(qSetquota<<8 | prjQuota)
	if _, _, e := unix.Syscall6(unix.SYS_QUOTACTL, cmd, uintptr(unsafe.Pointer(devp)), uintptr(id), uintptr(unsafe.Pointer(&dq)), 0, 0); e != 0 {
		return fmt.Errorf("quotactl Q_SETQUOTA on %s: %w (is the data partition mounted with prjquota?)", dev, e)
	}
	return nil
}

// mountSource returns the block device of the filesystem that holds path, from /proc/self/mountinfo (longest mount point wins).
func mountSource(path string) (string, error) {
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return "", err
	}
	defer f.Close()
	best, bestLen := "", -1
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		parts := strings.Split(sc.Text(), " - ")
		if len(parts) != 2 {
			continue
		}
		left, right := strings.Fields(parts[0]), strings.Fields(parts[1])
		if len(left) < 5 || len(right) < 2 {
			continue
		}
		mp := left[4]
		if (path == mp || strings.HasPrefix(path, strings.TrimSuffix(mp, "/")+"/")) && len(mp) > bestLen {
			best, bestLen = right[1], len(mp)
		}
	}
	if best == "" || !strings.HasPrefix(best, "/dev/") {
		return "", fmt.Errorf("no block device found for %s", path)
	}
	return best, nil
}
