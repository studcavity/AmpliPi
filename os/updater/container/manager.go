package container

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/studcavity/AmpliPi/os/updater/auth"
	"github.com/studcavity/AmpliPi/os/updater/release"
	"github.com/studcavity/AmpliPi/os/updater/run"
	"github.com/studcavity/AmpliPi/os/updater/sig"
	"github.com/studcavity/AmpliPi/os/updater/state"
)

// Clock is the time source, replaced by a fake in tests.
type Clock interface {
	Now() time.Time
	Sleep(ctx context.Context, d time.Duration) error
}

// RealClock is the wall clock.
type RealClock struct{}

// Now implements Clock.
func (RealClock) Now() time.Time { return time.Now() }

// Sleep implements Clock.
func (RealClock) Sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

const (
	quotaBytes     = 8 << 30
	healthTimeout  = 5 * time.Minute
	healthInterval = 5 * time.Second
	stopGrace      = 60 * time.Second
)

// Manager owns the container instances. All lifecycle calls are serialised by Lock/Unlock of the caller (the daemon), except
// the read-only accessors.
type Manager struct {
	P     Paths
	L     LXC
	R     run.Runner
	St    *state.Store
	Auth  *auth.Store
	Arch  string // "amd64" or "arm64"
	Clock Clock
	// Seams (set by New, replaced in tests)
	Node       func(path string) (uint32, uint32, bool)
	HostIP     func() (string, error)
	Health     func(ctx context.Context, ip string) error
	Quota      func(dir string, others []string) error
	Privileged bool // test seam: LXC without a user namespace; never set on a unit
	Chown      bool // apply the tar owners (needs root)

	// Op serialises install, restart, rollback and reboot against each other.
	Op sync.Mutex

	mu      sync.Mutex
	cur     *started // the instance started by this process
	restore string   // AMPLIPI_RESTORE_BACKUP for the next start
	halted  bool     // stopped on purpose (before a host reboot or power off): the monitor must not start it again
	notes   []string // what the status shows: quota failures, restores
}

type started struct {
	version  string
	instance string
	pub      []byte // per-start key
	synced   bool
}

// New makes a manager with the real seams.
func New(p Paths, l LXC, r run.Runner, st *state.Store, a *auth.Store, arch string) *Manager {
	return &Manager{P: p, L: l, R: r, St: st, Auth: a, Arch: arch, Clock: RealClock{}, Node: StatNode, HostIP: hostIP, Health: httpHealth, Chown: true,
		Quota: func(dir string, others []string) error { return SetProjectQuota(dir, others, quotaBytes) }}
}

func hostIP() (string, error) {
	ifc, err := net.InterfaceByName("br0")
	if err != nil {
		return "", err
	}
	addrs, err := ifc.Addrs()
	if err != nil {
		return "", err
	}
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil {
			return ipn.IP.String(), nil
		}
	}
	return "", errors.New("br0 has no IPv4 address")
}

// HostIP4 is the host's br0 IPv4 address.
func HostIP4() (string, error) { return hostIP() }

func httpHealth(ctx context.Context, ip string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+ip+"/healthcheck", nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthcheck: %s", resp.Status)
	}
	return nil
}

// Note records a message for the status.
func (m *Manager) Note(format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	log.Print(msg)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.notes = append(m.notes, msg)
	if len(m.notes) > 20 {
		m.notes = m.notes[len(m.notes)-20:]
	}
}

// Notes returns the recent notes.
func (m *Manager) Notes() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.notes...)
}

// Running returns the version of the instance this process started ("" if none), its per-start public key and whether the stored
// password hash was applied to it.
func (m *Manager) Running() (version string, pub []byte, synced bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cur == nil {
		return "", nil, false
	}
	return m.cur.version, m.cur.pub, m.cur.synced
}

// ContainerSide is the password side of the running, synced instance (nil otherwise): an instance that has not had the stored
// hash applied since its start is never read (review B4).
func (m *Manager) ContainerSide() auth.Side {
	m.mu.Lock()
	var instance string
	synced := false
	if m.cur != nil {
		instance, synced = m.cur.instance, m.cur.synced
	}
	m.mu.Unlock()
	if !synced {
		return nil
	}
	return auth.ContainerSide(m.R, m.P.LXCPath(), instance, m.P.Rootfs(instance))
}

// ContainerIP is the running instance's IPv4 address ("" if none), for the source check of the container key and the health check.
func (m *Manager) ContainerIP(ctx context.Context) string {
	m.mu.Lock()
	c := m.cur
	m.mu.Unlock()
	if c == nil {
		return ""
	}
	ip, _ := m.L.IP(ctx, c.instance)
	return ip
}

// writeIfChanged writes a file atomically only when its content differs, so an unchanged start writes nothing to flash.
func writeIfChanged(path string, content []byte, perm os.FileMode) error {
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, content) {
		return nil
	}
	return state.WriteFileAtomic(path, content, perm)
}

// start is the one function every start goes through (install, restart, rollback, boot): generate the configuration, write the
// environment, lxc-start, apply the stored password hash, and only then mark the instance synced.
func (m *Manager) start(ctx context.Context, version string) error {
	m.mu.Lock()
	m.halted = false
	m.mu.Unlock()
	instance := Instance(version)
	rootfs := m.P.Rootfs(instance)
	st := m.St.Get()
	hostIP, err := m.HostIP()
	if err != nil {
		return fmt.Errorf("no host address for host.json: %w", err)
	}
	_, i2cErr := os.Stat(filepath.Join(m.P.Dev, "i2c-1"))
	if err := writeIfChanged(filepath.Join(rootfs, "etc/amplipi/amplipi.env"), []byte(Env(i2cErr == nil, SoundDevicesPresent(m.P.Dev))), 0o644); err != nil {
		return err
	}
	if err := writeIfChanged(filepath.Join(rootfs, "etc/amplipi/host.json"), []byte(HostJSON(hostIP)), 0o644); err != nil {
		return err
	}
	seed, pub, err := sig.GenerateSeed() // a fresh key at every start; the seed only goes into the tmpfs config
	if err != nil {
		return err
	}
	m.mu.Lock()
	restore := m.restore
	m.mu.Unlock()
	cfg := LXCConfig(ConfigInput{Arch: m.Arch, Instance: instance, Rootfs: rootfs, MAC: st.MAC, Bridge: "br0",
		VolumeConfig: m.P.VolumeConfig(), VolumeState: m.P.VolumeState(), HostKeySeed: base64.StdEncoding.EncodeToString(seed),
		RestoreBackup: restore, LogFile: filepath.Join(m.P.RunDir(instance), "lxc.log"), Privileged: m.Privileged, Node: m.Node})
	if err := m.ensureVolumes(); err != nil {
		return err
	}
	if err := os.MkdirAll(m.P.RunDir(instance), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(m.P.RunDir(instance), "config"), []byte(cfg), 0o600); err != nil {
		return err
	}
	m.mu.Lock()
	m.cur = &started{version: version, instance: instance, pub: pub}
	m.mu.Unlock()
	if err := m.L.Start(ctx, instance); err != nil {
		return fmt.Errorf("start %s: %w", instance, err)
	}
	// apply the stored hash before anything may read this instance's hash
	if err := auth.ContainerSide(m.R, m.P.LXCPath(), instance, rootfs).Apply(ctx, m.Auth.Hash()); err != nil {
		return fmt.Errorf("apply the system password to %s: %w", instance, err)
	}
	m.mu.Lock()
	if m.cur != nil && m.cur.instance == instance {
		m.cur.synced = true
	}
	m.mu.Unlock()
	return nil
}

// stop stops the instance (60 s, then kill) and forgets it.
func (m *Manager) stop(ctx context.Context, version string) error {
	err := m.L.Stop(ctx, Instance(version), stopGrace)
	m.mu.Lock()
	if m.cur != nil && m.cur.version == version {
		m.cur = nil
	}
	m.mu.Unlock()
	return err
}

// waitHealthy polls the instance's /healthcheck until it answers 200 or the timeout passes.
func (m *Manager) waitHealthy(ctx context.Context, version string, timeout time.Duration) error {
	deadline := m.Clock.Now().Add(timeout)
	var last error = errors.New("no address yet")
	for m.Clock.Now().Before(deadline) {
		if ip, err := m.L.IP(ctx, Instance(version)); err == nil && ip != "" {
			if last = m.Health(ctx, ip); last == nil {
				return nil
			}
		}
		if err := m.Clock.Sleep(ctx, healthInterval); err != nil {
			return err
		}
	}
	return fmt.Errorf("%s not healthy after %v: %w", version, timeout, last)
}

// Healthy probes the running instance once.
func (m *Manager) Healthy(ctx context.Context) error {
	v, _, _ := m.Running()
	if v == "" {
		return errors.New("no running instance")
	}
	if st, err := m.L.State(ctx, Instance(v)); err != nil || st != "RUNNING" {
		return fmt.Errorf("instance state %q: %v", st, err)
	}
	ip, err := m.L.IP(ctx, Instance(v))
	if err != nil || ip == "" {
		return fmt.Errorf("no address: %v", err)
	}
	return m.Health(ctx, ip)
}

// Instances lists the unpacked instance versions.
func (m *Manager) Instances() []string {
	entries, _ := os.ReadDir(m.P.Containers())
	var v []string
	for _, e := range entries {
		if e.IsDir() && VersionOf(e.Name()) != "" {
			if _, err := os.Stat(m.P.Rootfs(e.Name())); err == nil {
				v = append(v, VersionOf(e.Name()))
			}
		}
	}
	sort.Slice(v, func(i, j int) bool { return release.CompareVersions(v[i], v[j]) < 0 })
	return v
}

func (m *Manager) removeInstance(version string) {
	dir := m.P.InstanceDir(Instance(version))
	os.RemoveAll(m.P.RunDir(Instance(version)))
	if err := os.RemoveAll(dir); err != nil {
		log.Printf("container: removing %s: %v", dir, err)
	}
	state.SyncDir(m.P.Containers())
}

// Install unpacks a verified image and switches to it: stop the old instance, start the new one, and keep it only if it becomes
// healthy within 5 minutes; otherwise roll back to the previous instance with its config backup restored and blacklist the version.
func (m *Manager) Install(ctx context.Context, vf release.VerifiedFile) error {
	if vf.Path() == "" {
		return errors.New("refusing to install: not a verified file")
	}
	version := vf.Version()
	instance := Instance(version)
	st := m.St.Get()
	if st.IsBlacklisted(version) {
		return fmt.Errorf("version %s is blacklisted", version)
	}
	if version == st.Installed { // unpacking would delete the rootfs of the running instance
		return fmt.Errorf("version %s is already installed", version)
	}
	if err := m.unpackInstance(vf, instance); err != nil {
		os.RemoveAll(m.P.InstanceDir(instance))
		return err
	}
	vf.Remove()
	if err := m.ensureVolumes(); err != nil {
		return err
	}
	if err := m.ensureDefaultPasswordFile(); err != nil {
		m.Note("default_password.txt: %v", err)
	}
	prev := st.Installed
	if prev == version {
		prev = st.Previous
	}
	if prev != "" && prev != version {
		if err := m.stop(ctx, prev); err != nil {
			log.Printf("container: stopping %s: %v", prev, err)
		}
	}
	m.mu.Lock()
	m.restore = ""
	m.mu.Unlock()
	err := m.start(ctx, version)
	if err == nil {
		err = m.waitHealthy(ctx, version, healthTimeout)
	}
	if err == nil {
		return m.commitInstall(version, prev)
	}
	log.Printf("container: %s failed to start healthy: %v", version, err)
	m.stop(ctx, version)
	reason := "did not become healthy after install: " + err.Error()
	if prev == "" {
		m.St.Update(func(s *state.State) { s.Blacklist[version] = state.Blacklisted{Reason: reason, At: m.Clock.Now()} })
		m.removeInstance(version)
		return fmt.Errorf("%s: %s (no previous instance to go back to)", version, reason)
	}
	backup := prev + "-to-" + version
	m.Note("%s failed (%s); rolled back to %s with config backup %s; changes made on %s are lost", version, err, prev, backup, version)
	m.mu.Lock()
	m.restore = backup
	m.mu.Unlock()
	rerr := m.start(ctx, prev)
	if rerr == nil {
		rerr = m.waitHealthy(ctx, prev, healthTimeout)
	}
	m.mu.Lock()
	m.restore = "" // cleared once the previous instance is healthy
	m.mu.Unlock()
	m.St.Update(func(s *state.State) {
		s.Installed, s.Previous = prev, ""
		s.Blacklist[version] = state.Blacklisted{Reason: reason, At: m.Clock.Now()}
	})
	m.removeInstance(version)
	if rerr != nil {
		return fmt.Errorf("%s failed and the rollback to %s failed too: %w", version, prev, rerr)
	}
	return fmt.Errorf("%s: %s; rolled back to %s", version, reason, prev)
}

func (m *Manager) commitInstall(version, prev string) error {
	err := m.St.Update(func(s *state.State) {
		s.Installed, s.Previous = version, prev
		if !s.IsKnownGood(version) {
			s.KnownGood = append(s.KnownGood, version)
		}
	})
	// keep exactly two instances: the new one and the rollback target
	for _, v := range m.Instances() {
		if v != version && v != prev {
			m.removeInstance(v)
		}
	}
	return err
}

// unpackInstance creates containers/<instance>, its quota and its rootfs from the verified image.
func (m *Manager) unpackInstance(vf release.VerifiedFile, instance string) error {
	dir := m.P.InstanceDir(instance)
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	var others []string
	for _, v := range m.Instances() {
		others = append(others, m.P.InstanceDir(Instance(v)))
	}
	if m.Quota != nil {
		if err := m.Quota(dir, others); err != nil {
			m.Note("no 8 GiB quota on %s: %v", instance, err) // protection, not correctness: the instance still works
		}
	}
	tmp := filepath.Join(dir, "rootfs.tmp")
	err := Unpack(vf, tmp, UnpackOptions{Chown: m.Chown, Metadata: m.checkMetadata(vf.Version())})
	if err != nil {
		return fmt.Errorf("unpack %s: %w", vf.Version(), err)
	}
	if err := syncTree(tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(dir, "rootfs")); err != nil {
		return err
	}
	return state.SyncDir(dir)
}

func syncTree(dir string) error {
	fd, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	return unix.Syncfs(fd)
}

// checkMetadata makes sure the image's metadata.json describes the release being installed on this architecture.
func (m *Manager) checkMetadata(version string) func([]byte) error {
	return func(raw []byte) error {
		var md struct {
			OS      string `json:"os"`
			Version string `json:"version"`
			Arch    string `json:"architecture"`
		}
		if err := json.Unmarshal(raw, &md); err != nil {
			return fmt.Errorf("metadata.json: %w", err)
		}
		if md.OS != "amplipi" || md.Version != version || md.Arch != m.Arch {
			return fmt.Errorf("metadata.json is for %s %s %s, not amplipi %s %s", md.OS, md.Version, md.Arch, version, m.Arch)
		}
		return nil
	}
}

// ensureVolumes creates the two persistent directories. The config one is made for the app's user (uid 1000 in the container,
// the same number on disk because the mounts are idmapped): created root-owned, the app cannot write its house.json and never
// starts. An existing directory keeps its owner, so the user's data is never touched.
func (m *Manager) ensureVolumes() error {
	if _, err := os.Stat(m.P.VolumeConfig()); os.IsNotExist(err) {
		if err := os.MkdirAll(m.P.VolumeConfig(), 0o755); err != nil {
			return err
		}
		if m.Chown {
			if err := os.Chown(m.P.VolumeConfig(), 1000, 1000); err != nil {
				return err
			}
		}
	}
	return os.MkdirAll(m.P.VolumeState(), 0o755)
}

// ensureDefaultPasswordFile mirrors scripts/set_pass: the default password goes to the config volume only while it is in use
// and only if the file does not exist.
func (m *Manager) ensureDefaultPasswordFile() error {
	if !m.Auth.DefaultInUse() {
		return nil
	}
	p := filepath.Join(m.P.VolumeConfig(), "default_password.txt")
	if _, err := os.Stat(p); err == nil {
		return nil
	}
	if err := state.WriteFileAtomic(p, []byte(m.Auth.DefaultPassword()+"\n"), 0o600); err != nil {
		return err
	}
	if m.Chown {
		return os.Chown(p, 1000, 1000)
	}
	return nil
}

// Boot starts the installed instance when the updater starts. A container that is already running (the updater restarted) is
// adopted: its per-start key is re-derived from the seed in the tmpfs config.
func (m *Manager) Boot(ctx context.Context) error {
	st := m.St.Get()
	if st.Installed == "" {
		return nil
	}
	instance := Instance(st.Installed)
	if _, err := os.Stat(m.P.Rootfs(instance)); err != nil {
		return fmt.Errorf("installed instance %s is missing: %w", instance, err)
	}
	if state, _ := m.L.State(ctx, instance); state == "RUNNING" {
		if pub := derivePub(filepath.Join(m.P.RunDir(instance), "config")); pub != nil {
			m.mu.Lock()
			m.cur = &started{version: st.Installed, instance: instance, pub: pub, synced: true}
			m.mu.Unlock()
			return nil
		}
		m.stop(ctx, st.Installed) // no way to verify its requests: start it again with a fresh key
	}
	return m.start(ctx, st.Installed)
}

// derivePub reads AMPLIPI_HOST_KEY from a generated config and returns the matching public key.
func derivePub(config string) []byte {
	b, err := os.ReadFile(config)
	if err != nil {
		return nil
	}
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(line, "lxc.environment = AMPLIPI_HOST_KEY="); ok {
			seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(v))
			if err != nil {
				return nil
			}
			pub, err := sig.PublicKey(seed)
			if err != nil {
				return nil
			}
			return pub
		}
	}
	return nil
}

// Restart stops the running instance and starts it again through the start function.
func (m *Manager) Restart(ctx context.Context) error {
	st := m.St.Get()
	if st.Installed == "" {
		return errors.New("no installed instance")
	}
	if err := m.stop(ctx, st.Installed); err != nil {
		log.Printf("container: stop before restart: %v", err)
	}
	return m.start(ctx, st.Installed)
}

// Rollback switches to the previous instance, restoring the config backup when asked, and blacklists the current version.
func (m *Manager) Rollback(ctx context.Context, restoreConfig bool, reason string) error {
	st := m.St.Get()
	cur, prev := st.Installed, st.Previous
	if prev == "" {
		return errors.New("no previous instance to roll back to")
	}
	if _, err := os.Stat(m.P.Rootfs(Instance(prev))); err != nil {
		return fmt.Errorf("the previous instance %s is gone: %w", prev, err)
	}
	if err := m.stop(ctx, cur); err != nil {
		log.Printf("container: stop before rollback: %v", err)
	}
	m.mu.Lock()
	m.restore = ""
	if restoreConfig {
		m.restore = prev + "-to-" + cur
	}
	m.mu.Unlock()
	if restoreConfig {
		m.Note("rolling back %s to %s and restoring the config backup %s-to-%s; changes made on %s are lost", cur, prev, prev, cur, cur)
	} else {
		m.Note("rolling back %s to %s, keeping the current config", cur, prev)
	}
	err := m.start(ctx, prev)
	if err == nil {
		err = m.waitHealthy(ctx, prev, healthTimeout)
	}
	m.mu.Lock()
	m.restore = ""
	m.mu.Unlock()
	if uerr := m.St.Update(func(s *state.State) {
		s.Installed, s.Previous = prev, ""
		s.Blacklist[cur] = state.Blacklisted{Reason: reason, At: m.Clock.Now()}
	}); uerr != nil {
		return uerr
	}
	m.removeInstance(cur)
	return err
}

// Status describes the container for the API.
type Status struct {
	Running    string   `json:"running"`
	Installed  string   `json:"installed"`
	Previous   string   `json:"previous"`
	KnownGood  []string `json:"known_good"`
	State      string   `json:"state"`
	LastHealth string   `json:"last_health"`
}

// Status reads the container's state without changing anything.
func (m *Manager) Status(ctx context.Context) Status {
	st := m.St.Get()
	s := Status{Installed: st.Installed, Previous: st.Previous, KnownGood: st.KnownGood, State: "none"}
	if v, _, _ := m.Running(); v != "" {
		s.Running = v
		if state, err := m.L.State(ctx, Instance(v)); err == nil {
			s.State = strings.ToLower(state)
		}
	}
	return s
}

// StopRunning stops the running instance (60 s, then kill) and forgets it, so the monitor does not restart it (before a host reboot).
func (m *Manager) StopRunning(ctx context.Context) error {
	v, _, _ := m.Running()
	if v == "" {
		return nil
	}
	m.mu.Lock()
	m.halted = true
	m.mu.Unlock()
	return m.stop(ctx, v)
}

// Halted says the instance was stopped on purpose, so nothing should start it again.
func (m *Manager) Halted() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.halted
}
