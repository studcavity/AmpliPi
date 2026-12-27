package osupdate

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

const sector = 512

// The layout step 06 leaves behind (state DONE), in sectors; the same numbers as os/initramfs/partition.sh.
const (
	p1Start, p1Size = 2048, 524288
	p2Start, p2Size = 526336, 1048576
	p3Start, p3Size = 1574912, 1048576
	p4Start, p4Min  = 2623488, 2097152
)

const (
	guidESP   = "c12a7328-f81f-11d2-ba4b-00a0c93ec93b"
	guidLinux = "0fc63daf-8483-4772-8e79-3d69d8477de4"
)

// PartInfo is one partition table entry (start and size in 512-byte sectors; type is a lowercase GUID or hex type byte).
type PartInfo struct {
	N           int
	Start, Size int64
	Type        string
}

// ReadTable parses the MBR or GPT of r (no checksums: the layout check compares the exact numbers instead).
func ReadTable(r io.ReaderAt) (table string, parts []PartInfo, err error) {
	var mbr [sector]byte
	if _, err := r.ReadAt(mbr[:], 0); err != nil {
		return "", nil, fmt.Errorf("read the first sector: %w", err)
	}
	if mbr[510] != 0x55 || mbr[511] != 0xaa {
		return "", nil, errors.New("no partition table")
	}
	protective := false
	var mp []PartInfo
	for i := 0; i < 4; i++ {
		e := mbr[446+16*i : 462+16*i]
		if e[4] == 0 {
			continue
		}
		protective = protective || e[4] == 0xee
		mp = append(mp, PartInfo{N: i + 1, Type: fmt.Sprintf("%02x", e[4]),
			Start: int64(binary.LittleEndian.Uint32(e[8:])), Size: int64(binary.LittleEndian.Uint32(e[12:]))})
	}
	if !protective {
		return "dos", mp, nil
	}
	var hdr [92]byte
	if _, err := r.ReadAt(hdr[:], sector); err != nil || !bytes.Equal(hdr[:8], []byte("EFI PART")) {
		return "", nil, errors.New("protective MBR without a GPT header")
	}
	entries, n, size := int64(binary.LittleEndian.Uint64(hdr[72:])), binary.LittleEndian.Uint32(hdr[80:]), binary.LittleEndian.Uint32(hdr[84:])
	if size < 128 || size > 4096 || n > 256 {
		return "", nil, errors.New("unusual GPT entry array")
	}
	buf := make([]byte, int(n)*int(size))
	if _, err := r.ReadAt(buf, entries*sector); err != nil {
		return "", nil, fmt.Errorf("read the GPT entries: %w", err)
	}
	for i := 0; i < int(n); i++ {
		e := buf[i*int(size) : (i+1)*int(size)]
		if bytes.Equal(e[:16], make([]byte, 16)) {
			continue
		}
		first, last := int64(binary.LittleEndian.Uint64(e[32:])), int64(binary.LittleEndian.Uint64(e[40:]))
		parts = append(parts, PartInfo{N: i + 1, Type: guid(e[:16]), Start: first, Size: last - first + 1})
	}
	return "gpt", parts, nil
}

func guid(b []byte) string {
	return fmt.Sprintf("%08x-%04x-%04x-%x-%x", binary.LittleEndian.Uint32(b), binary.LittleEndian.Uint16(b[4:]), binary.LittleEndian.Uint16(b[6:]), b[8:10], b[10:16])
}

// Disk is the boot disk: a block device on a unit, a regular file in tests (no loop devices are needed).
type Disk struct {
	Path string
	Arch string // x86_64 (GPT) or arm64 (MBR)
	f    *os.File
	dev  bool
}

// OpenDisk opens path read-write.
func OpenDisk(path, arch string) (*Disk, error) {
	if arch != "x86_64" && arch != "arm64" {
		return nil, fmt.Errorf("unknown architecture %q", arch)
	}
	f, err := os.OpenFile(path, os.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	return &Disk{Path: path, Arch: arch, f: f, dev: fi.Mode()&os.ModeDevice != 0}, nil
}

// Close closes the disk.
func (d *Disk) Close() error { return d.f.Close() }

// Node is the device node of partition n ("" for a disk image file); names that end in a digit take a "p" (mmcblk0p1).
func (d *Disk) Node(n int) string {
	if !d.dev {
		return ""
	}
	if last := d.Path[len(d.Path)-1]; last >= '0' && last <= '9' {
		return fmt.Sprintf("%sp%d", d.Path, n)
	}
	return fmt.Sprintf("%s%d", d.Path, n)
}

// CheckLayout refuses unless the disk is exactly step 06's DONE layout: four partitions at the known sectors and types, partition 1 a
// FAT labelled AMPLIPIBOOT, partition 4 an ext4 labelled amplipi-data. Partition 3 (a slot) is never probed, it may hold anything.
func (d *Disk) CheckLayout() (parts []PartInfo, err error) {
	table, parts, err := ReadTable(d.f)
	if err != nil {
		return nil, err
	}
	wantTable, t1, t2 := "gpt", guidESP, guidLinux
	if d.Arch == "arm64" {
		wantTable, t1, t2 = "dos", "0c", "83"
	}
	if table != wantTable {
		return nil, fmt.Errorf("partition table is %s, want %s", table, wantTable)
	}
	if len(parts) != 4 {
		return nil, fmt.Errorf("%d partitions, want 4", len(parts))
	}
	for i, w := range []struct {
		start, size int64
		min         bool
		typ         string
	}{{p1Start, p1Size, false, t1}, {p2Start, p2Size, false, t2}, {p3Start, p3Size, false, t2}, {p4Start, p4Min, true, t2}} {
		p := parts[i]
		if p.N != i+1 || p.Start != w.start || (!w.min && p.Size != w.size) || (w.min && p.Size < w.size) || p.Type != w.typ {
			return nil, fmt.Errorf("partition %d is %+v: not the layout of the first-boot partitioning", i+1, p)
		}
	}
	var b [128]byte
	if _, err := d.f.ReadAt(b[:], p1Start*sector); err != nil {
		return nil, err
	}
	// FAT32 boot sector: extended boot signature 0x29 at 66, the 11-byte label at 71
	if b[66] != 0x29 || strings.TrimRight(string(b[71:82]), " ") != "AMPLIPIBOOT" {
		return nil, errors.New("partition 1 is not a FAT labelled AMPLIPIBOOT")
	}
	var sb [1024]byte
	if _, err := d.f.ReadAt(sb[:], p4Start*sector+1024); err != nil {
		return nil, err
	}
	if binary.LittleEndian.Uint16(sb[56:]) != 0xef53 || strings.TrimRight(string(sb[120:136]), "\x00") != "amplipi-data" {
		return nil, errors.New("partition 4 is not an ext4 labelled amplipi-data")
	}
	return parts, nil
}

// Part is one partition opened for reading and writing; it never reaches outside its own sectors.
type Part struct {
	f    *os.File
	off  int64
	size int64
	own  bool // f is ours (a device node)
}

// Open opens partition n of a table that CheckLayout accepted. On a unit that is its device node; on an image file a window.
func (d *Disk) Open(parts []PartInfo, n int) (*Part, error) {
	for _, p := range parts {
		if p.N != n {
			continue
		}
		if node := d.Node(n); node != "" {
			f, err := os.OpenFile(node, os.O_RDWR|unix.O_CLOEXEC, 0)
			if err != nil {
				return nil, err
			}
			size, err := f.Seek(0, io.SeekEnd)
			if err != nil || size != p.Size*sector {
				f.Close()
				return nil, fmt.Errorf("%s is %d bytes, the table says %d", node, size, p.Size*sector)
			}
			return &Part{f: f, size: size, own: true}, nil
		}
		return &Part{f: d.f, off: p.Start * sector, size: p.Size * sector}, nil
	}
	return nil, fmt.Errorf("no partition %d", n)
}

// Size is the partition's size in bytes.
func (p *Part) Size() int64 { return p.size }

// ReadAt implements io.ReaderAt within the partition.
func (p *Part) ReadAt(b []byte, off int64) (int, error) {
	if off < 0 || off+int64(len(b)) > p.size {
		return 0, io.ErrUnexpectedEOF
	}
	return p.f.ReadAt(b, p.off+off)
}

// WriteAt implements io.WriterAt within the partition.
func (p *Part) WriteAt(b []byte, off int64) (int, error) {
	if off < 0 || off+int64(len(b)) > p.size {
		return 0, errors.New("write beyond the end of the partition")
	}
	return p.f.WriteAt(b, p.off+off)
}

// Sync flushes to the device and drops the clean page cache, so a following read-back comes from the medium and not from memory.
// shortcut: not O_DIRECT; fsync plus POSIX_FADV_DONTNEED, which the kernel honours for clean block device pages. Upgrade if a
// device is found where read-back still hits the cache.
func (p *Part) Sync() error {
	if err := p.f.Sync(); err != nil {
		return err
	}
	unix.Fadvise(int(p.f.Fd()), p.off, p.size, unix.FADV_DONTNEED)
	return nil
}

// Close closes a device node (an image file stays open with its disk).
func (p *Part) Close() error {
	if p.own {
		return p.f.Close()
	}
	return nil
}
