package container

import (
	"crypto/rand"
	"io"
	"os"
	"path/filepath"
	"testing"
)

type countingFile struct {
	io.ReadCloser
	reads *int
}

func (c countingFile) Read(p []byte) (int, error) { *c.reads++; return c.ReadCloser.Read(p) }

// the xz reader reads its input a byte at a time; Unpack must buffer it, or a real image (300 MB) costs hundreds of millions of syscalls
func TestUnpackReadsTheImageInBigBlocks(t *testing.T) {
	big := make([]byte, 2<<20)
	rand.Read(big)
	for i := range big {
		big[i] &= 3 // four symbols: the compressed stream is entropy coded, which the xz reader consumes byte by byte
	}
	root := t.TempDir()
	vf := verified(t, filepath.Join(root, "dl"), "1.2.3", makeTarXZ(t, meta("1.2.3", "amd64"), dir("rootfs", 0o755), file("rootfs/big", string(big), 0o644)))
	var reads int
	openImage = func(p string) (io.ReadCloser, error) {
		f, err := os.Open(p)
		return countingFile{f, &reads}, err
	}
	t.Cleanup(func() { openImage = func(p string) (io.ReadCloser, error) { return os.Open(p) } })
	must(t, Unpack(vf, filepath.Join(root, "out"), UnpackOptions{}))
	fi, _ := os.Stat(vf.Path())
	if reads > int(fi.Size()/4096)+16 {
		t.Fatalf("%d reads for a %d byte image: the input is not buffered", reads, fi.Size())
	}
}
