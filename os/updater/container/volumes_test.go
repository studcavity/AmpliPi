package container

import (
	"os"
	"syscall"
	"testing"
)

// the app runs as uid 1000 in the container and writes house.json into this directory: a root-owned one stops it from starting
func TestConfigVolumeIsOwnedByTheAppUser(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root to chown (run with sudo)")
	}
	r := newRig(t)
	r.m.Chown = true
	must(t, r.install("1.0.0"))
	var st syscall.Stat_t
	must(t, syscall.Stat(r.m.P.VolumeConfig(), &st))
	if st.Uid != 1000 || st.Gid != 1000 {
		t.Fatalf("volumes/config is owned by %d:%d", st.Uid, st.Gid)
	}
	must(t, syscall.Stat(r.m.P.VolumeConfig()+"/default_password.txt", &st))
	if st.Uid != 1000 {
		t.Fatal("default_password.txt owner", st.Uid)
	}
	// an existing directory keeps its owner
	must(t, os.Chown(r.m.P.VolumeConfig(), 4242, 4242))
	must(t, r.install("1.1.0"))
	must(t, syscall.Stat(r.m.P.VolumeConfig(), &st))
	if st.Uid != 4242 {
		t.Fatal("an existing config volume was chowned", st.Uid)
	}
}
