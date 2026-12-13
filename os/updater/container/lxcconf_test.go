package container

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden files")

func fakeNode(path string) (uint32, uint32, bool) {
	switch path {
	case "/dev/i2c-1":
		return 89, 1, true
	case "/dev/spidev1.0":
		return 153, 0, true
	case "/dev/gpiochip0":
		return 254, 0, true
	case "/dev/gpiomem":
		return 242, 0, true
	}
	return 0, 0, false // the other nodes do not exist on this host: mounted optionally, no device allow line
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	p := filepath.Join("testdata", name)
	if *update {
		os.WriteFile(p, []byte(got), 0o644)
	}
	want, err := os.ReadFile(p)
	if err != nil || string(want) != got {
		t.Fatalf("%s differs from the golden file (run go test -update):\n%s", name, got)
	}
}

func input(arch string) ConfigInput {
	return ConfigInput{Arch: arch, Instance: "amplipi-1-2-3", Rootfs: "/var/lib/amplipi-updater/containers/amplipi-1-2-3/rootfs", MAC: "02:aa:bb:cc:dd:ee",
		Bridge: "br0", VolumeConfig: "/var/lib/amplipi-updater/volumes/config", VolumeState: "/var/lib/amplipi-updater/volumes/state",
		HostKeySeed: "c2VlZA==", LogFile: "/run/amplipi-updater/lxc/amplipi-1-2-3/lxc.log", Node: fakeNode}
}

func TestLXCConfigGolden(t *testing.T) {
	golden(t, "lxc-arm64.golden", LXCConfig(input("arm64")))
	golden(t, "lxc-amd64.golden", LXCConfig(input("amd64")))
	rb := input("amd64")
	rb.RestoreBackup = "1.2.2-to-1.2.3"
	golden(t, "lxc-amd64-restore.golden", LXCConfig(rb))
}

func TestLXCConfigProperties(t *testing.T) {
	c := LXCConfig(input("arm64"))
	for _, want := range []string{"lxc.idmap = u 0 100000 65536", "lxc.idmap = g 0 100000 65536", "lxc.rootfs.options = idmap=container",
		"lxc.net.0.hwaddr = 02:aa:bb:cc:dd:ee", "lxc.net.0.link = br0", "lxc.cgroup2.devices.allow = c 89:1 rwm", "lxc.environment = AMPLIPI_HOST_KEY=c2VlZA=="} {
		if !strings.Contains(c, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(c, "RESTORE") || strings.Contains(c, "c 0:0") {
		t.Error("restore marker or a bogus device line")
	}
	if a := LXCConfig(input("amd64")); strings.Contains(a, "i2c") || strings.Contains(a, "spidev") {
		t.Error("hardware passthrough on amd64")
	}
	p := input("amd64")
	p.Privileged = true
	if c := LXCConfig(p); strings.Contains(c, "idmap") || strings.Contains(c, "userns") {
		t.Error("privileged test seam still has a user namespace")
	}
}

func TestEnv(t *testing.T) {
	if got := Env(true, true); got != "MOCK_CTRL=false\nAMPLIPI_EXPECT_HW=true\nMOCK_STREAMS=false\n" {
		t.Fatal(got)
	}
	if got := Env(false, false); got != "MOCK_CTRL=true\nAMPLIPI_EXPECT_HW=false\nMOCK_STREAMS=true\n" {
		t.Fatal(got)
	}
	if HostJSON("10.1.2.3") != "{\"updater_url\": \"http://10.1.2.3:5001\"}\n" {
		t.Fatal(HostJSON("10.1.2.3"))
	}
}

func TestInstanceNames(t *testing.T) {
	if Instance("1.2.3") != "amplipi-1-2-3" || VersionOf("amplipi-1-2-3") != "1.2.3" || VersionOf("other") != "" {
		t.Fatal("names")
	}
}
