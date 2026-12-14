// Command amplipi-updater is the host-side service that keeps the AmpliPi container installed, verified, running and
// rolled back when it fails, and serves the signed HTTP API on port 5001. `amplipi-updater keys ...` manages enrolled
// client keys over SSH. See okf/operations/host-updater.md.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/studcavity/AmpliPi/os/updater/api"
	"github.com/studcavity/AmpliPi/os/updater/auth"
	"github.com/studcavity/AmpliPi/os/updater/container"
	"github.com/studcavity/AmpliPi/os/updater/daemon"
	"github.com/studcavity/AmpliPi/os/updater/host"
	"github.com/studcavity/AmpliPi/os/updater/run"
	"github.com/studcavity/AmpliPi/os/updater/web"
)

// version is set with -ldflags '-X main.version=...'.
var version = "dev"

const usage = `usage:
  amplipi-updater [serve]                     run the service (OpenRC does this)
  amplipi-updater keys add NAME ALG PEMFILE   enroll a client key (ALG: ml-dsa-87 or ecdsa-p384-sha384)
  amplipi-updater keys list
  amplipi-updater keys remove ID
  amplipi-updater version`

func main() {
	log.SetFlags(0) // logs go to stderr; OpenRC sends them to syslog, which has its own timestamps
	args := os.Args[1:]
	var err error
	switch {
	case len(args) == 0 || args[0] == "serve":
		err = serve()
	case args[0] == "keys":
		err = keys(args[1:], os.Stdout)
	case args[0] == "version":
		fmt.Println(version)
	default:
		err = errors.New(usage)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "amplipi-updater:", err)
		os.Exit(1)
	}
}

func dataDir() string {
	if d := os.Getenv("AMPLIPI_UPDATER_DATA"); d != "" {
		return d
	}
	return container.DefaultPaths().Data
}

func keys(args []string, out io.Writer) error {
	clients, err := auth.OpenClients(dataDir())
	if err != nil {
		return err
	}
	switch {
	case len(args) == 4 && args[0] == "add":
		pem, err := os.ReadFile(args[3])
		if err != nil {
			return err
		}
		c, err := clients.Add(args[1], args[2], string(pem), "ssh")
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "enrolled %s (%s) as %s\n", c.Name, c.Alg, c.ID) // the running service notices the file change
	case len(args) == 1 && args[0] == "list":
		for _, c := range clients.List() {
			fmt.Fprintf(out, "%s\t%s\t%s\t%s\t%s\n", c.ID, c.Name, c.Alg, c.Via, c.Added.Format(time.RFC3339))
		}
	case len(args) == 2 && args[0] == "remove":
		if err := clients.Remove(args[1], ""); err != nil {
			return err
		}
		fmt.Fprintln(out, "removed", args[1])
	default:
		return errors.New(usage)
	}
	return nil
}

func serve() error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	listen := fs.String("listen", ":5001", "HTTP listen address")
	sshListen := fs.String("ssh-listen", ":22", "address that forwards to the container's SSH (empty: off)")
	if len(os.Args) > 2 {
		fs.Parse(os.Args[2:])
	}
	arch := runtime.GOARCH
	if arch != "amd64" && arch != "arm64" {
		return fmt.Errorf("unsupported architecture %s", arch)
	}
	paths := container.DefaultPaths()
	paths.Data = dataDir()
	if d := os.Getenv("AMPLIPI_UPDATER_RUN"); d != "" {
		paths.Run = d
	}
	r := run.Exec{}
	d, err := daemon.New(daemon.Config{
		Version: version, Paths: paths, Host: host.DefaultConfig(), Arch: arch,
		SquashKeys: "/etc/amplipi-updater/keys", SSHKeysFile: "/data/host/ssh/pi_authorized_keys",
		L: container.CLI{R: r, Path: paths.LXCPath()}, R: r, Chown: os.Geteuid() == 0,
		// test seam for hosts that cannot start unprivileged LXC containers (a sandbox); never set on a unit
		Privileged: os.Getenv("AMPLIPI_UPDATER_PRIVILEGED") == "1",
	})
	if err != nil {
		return err
	}
	if osm, err := newOS(d, r); err != nil {
		log.Printf("OS updates are off: %v", err)
	} else {
		d.SetOS(osm)
	}
	log.Printf("amplipi-updater %s starting on %s (OS %s)", version, arch, d.Cfg.Host.OSVersion())
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	if *sshListen != "" {
		fw := &container.Forwarder{Addr: *sshListen, Target: func() (string, bool) {
			ip := d.M.ContainerIP(context.Background())
			return ip + ":22", ip != ""
		}}
		if err := fw.Start(); err != nil {
			log.Printf("ssh forward: %v (the container's own address still serves port 22)", err)
		}
	}
	srv := &http.Server{Addr: *listen, Handler: (&api.Server{D: d, Static: web.FS, PowerDelay: time.Second}).Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(sctx)
	}()
	go d.Run(ctx) // the container keeps running when the updater stops or restarts; it is adopted at the next start
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
