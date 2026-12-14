// Package container runs the AmpliPi container with plain LXC: unpacking verified images, generating the LXC configuration,
// starting, health polling, restart and rollback.
package container

import (
	"path/filepath"
	"strings"
)

// Paths are the host locations the updater uses; tests point them at a temporary directory.
type Paths struct {
	Data        string // /var/lib/amplipi-updater
	Run         string // /run/amplipi-updater
	Dev         string // /dev
	HostShadow  string // /etc/shadow
	OSRelease   string // /etc/amplipi-os-release
	SysClassNet string // /sys/class/net
}

// DefaultPaths are the real locations.
func DefaultPaths() Paths {
	return Paths{Data: "/var/lib/amplipi-updater", Run: "/run/amplipi-updater", Dev: "/dev", HostShadow: "/etc/shadow",
		OSRelease: "/etc/amplipi-os-release", SysClassNet: "/sys/class/net"}
}

// LXCPath is the -P argument of every lxc command.
func (p Paths) LXCPath() string { return filepath.Join(p.Run, "lxc") }

// Containers is the directory of unpacked instances.
func (p Paths) Containers() string { return filepath.Join(p.Data, "containers") }

// Downloads is the download directory.
func (p Paths) Downloads() string { return filepath.Join(p.Data, "downloads") }

// Instance is the LXC name of a version: dots become dashes ("1.2.3" is "amplipi-1-2-3").
func Instance(version string) string { return "amplipi-" + strings.ReplaceAll(version, ".", "-") }

// VersionOf is the inverse of Instance; "" for a name that is not an instance.
func VersionOf(instance string) string {
	if !strings.HasPrefix(instance, "amplipi-") {
		return ""
	}
	return strings.ReplaceAll(strings.TrimPrefix(instance, "amplipi-"), "-", ".")
}

// InstanceDir is containers/<instance>.
func (p Paths) InstanceDir(instance string) string { return filepath.Join(p.Containers(), instance) }

// Rootfs is the unpacked root filesystem of an instance.
func (p Paths) Rootfs(instance string) string {
	return filepath.Join(p.InstanceDir(instance), "rootfs")
}

// RunDir is the tmpfs directory of an instance's generated LXC configuration.
func (p Paths) RunDir(instance string) string { return filepath.Join(p.LXCPath(), instance) }

// VolumeConfig is the persistent AmpliPi config directory bind-mounted into every instance.
func (p Paths) VolumeConfig() string { return filepath.Join(p.Data, "volumes", "config") }

// VolumeState is the persistent state directory (SSH host keys, config backups, last version).
func (p Paths) VolumeState() string { return filepath.Join(p.Data, "volumes", "state") }
