package main

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/studcavity/AmpliPi/os/updater/container"
	"github.com/studcavity/AmpliPi/os/updater/daemon"
	"github.com/studcavity/AmpliPi/os/updater/host"
	"github.com/studcavity/AmpliPi/os/updater/osupdate"
	"github.com/studcavity/AmpliPi/os/updater/run"
	"github.com/studcavity/AmpliPi/os/updater/wdt"
)

// newOS builds the OS manager for this boot: the initramfs's files in /run/amplipi say which slot booted and from which disk. A
// machine that did not boot that way (a development host) gets an error and keeps host.NoOS.
func newOS(d *daemon.Daemon, r run.Runner) (host.OSManager, error) {
	runDir := os.Getenv("AMPLIPI_RUN_AMPLIPI")
	if runDir == "" {
		runDir = "/run/amplipi"
	}
	boot, err := osupdate.ReadBoot(runDir)
	if err != nil {
		return nil, err
	}
	if boot.Disk == "" {
		return nil, fmt.Errorf("%s/disk is empty", runDir)
	}
	arch := "x86_64"
	if runtime.GOARCH == "arm64" {
		arch = "arm64"
	}
	disk, err := osupdate.OpenDisk("/dev/"+boot.Disk, arch)
	if err != nil {
		return nil, err
	}
	cmdline, err := os.ReadFile("/proc/cmdline")
	if err != nil {
		return nil, err
	}
	mnt := osupdate.ExecMounter{R: r, Dir: "/run/amplipi-boot"}
	var fw osupdate.Firmware = &osupdate.EFI{R: r, Disk: "/dev/" + boot.Disk, St: d.State}
	if arch == "arm64" {
		fw = osupdate.Pi{RebootTryboot: rebootTryboot}
	}
	return &osupdate.Manager{
		Boot: boot, Arch: arch, St: d.State, FW: fw, Mnt: mnt, Node1: disk.Node(1), Clock: container.RealClock{}, RunDir: runDir, Version: d.Cfg.Host.OSVersion(),
		Inst: &osupdate.Installer{Boot: boot, Arch: arch, Cmdline: string(cmdline), BootStatus: d.Cfg.Host.BootStatus, OSVersion: d.Cfg.Host.OSVersion(),
			Disk: disk, Mnt: mnt, R: r},
		HostChecks: d.HostCheck, Container: d.KnownGoodContainer, StopContainer: d.StopContainer,
		Reboot:       func(ctx context.Context) error { _, err := r.Run(ctx, 30e9, nil, "reboot"); return err },
		OpenWatchdog: func() (wdt.Device, error) { return wdt.Open(wdt.Path) },
	}, nil
}

// rebootTryboot is reboot(2) with LINUX_REBOOT_CMD_RESTART2 and "0 tryboot": the Raspberry Pi firmware boots the [tryboot]
// section of config.txt once. Not run anywhere yet (it needs a Pi); the argument and command come from the Raspberry Pi docs.
func rebootTryboot() error {
	syscall.Sync()
	arg := append([]byte("0 tryboot"), 0)
	_, _, errno := syscall.Syscall6(syscall.SYS_REBOOT, syscall.LINUX_REBOOT_MAGIC1, syscall.LINUX_REBOOT_MAGIC2, syscall.LINUX_REBOOT_CMD_RESTART2,
		uintptr(unsafe.Pointer(&arg[0])), 0, 0)
	if errno != 0 {
		return errno
	}
	return nil
}
