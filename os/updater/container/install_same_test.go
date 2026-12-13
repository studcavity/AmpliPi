package container

import (
	"os"
	"testing"
)

// installing the version that is running would delete its rootfs first
func TestInstallRefusesTheRunningVersion(t *testing.T) {
	r := newRig(t)
	must(t, r.install("1.0.0"))
	if err := r.install("1.0.0"); err == nil {
		t.Fatal("accepted")
	}
	if _, err := os.Stat(r.m.P.Rootfs(Instance("1.0.0")) + "/etc/hostname"); err != nil {
		t.Fatalf("the running instance's rootfs is gone: %v", err)
	}
}
