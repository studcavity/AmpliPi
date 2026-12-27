package container

import (
	"io"
	"log"
	"net"
	"sync"
	"time"
)

// Forwarder copies each TCP connection on its listener to the container's SSH port while the container runs (a few lines of
// net and io.Copy, replacing Incus's proxy device; the host's own SSH is on 2222).
type Forwarder struct {
	Addr   string                // ":22"
	Target func() (string, bool) // the container's "ip:22" when it runs
	ln     net.Listener
	wg     sync.WaitGroup
}

// Start listens and serves in the background.
func (f *Forwarder) Start() error {
	ln, err := net.Listen("tcp", f.Addr)
	if err != nil {
		return err
	}
	f.ln = ln
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			f.wg.Add(1)
			go func() { defer f.wg.Done(); f.handle(c) }()
		}
	}()
	return nil
}

// Close stops listening.
func (f *Forwarder) Close() { f.ln.Close() }

// Port is the listening address (for tests that listen on port 0).
func (f *Forwarder) Port() string { return f.ln.Addr().String() }

func (f *Forwarder) handle(c net.Conn) {
	defer c.Close()
	target, ok := f.Target()
	if !ok {
		return
	}
	d, err := net.DialTimeout("tcp", target, 5*time.Second)
	if err != nil {
		log.Printf("ssh forward: %v", err)
		return
	}
	defer d.Close()
	done := make(chan struct{}, 2)
	go func() { io.Copy(d, c); done <- struct{}{} }()
	go func() { io.Copy(c, d); done <- struct{}{} }()
	<-done
}
