// Package wdt drives a Linux watchdog device (/dev/watchdog): set the timeout, keep it fed, and close it either leaving it
// running (the initramfs arms it for a trial boot and exits) or with the magic character "V" that stops it (a committed trial).
package wdt

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// Path is the watchdog device.
const Path = "/dev/watchdog"

// Device is an open watchdog (replaced by a fake in tests).
type Device interface {
	SetTimeout(seconds int) error
	Keepalive() error
	// Close closes the device and leaves the watchdog running: it resets the machine when the timeout passes unless it is
	// opened again and fed.
	Close() error
	// MagicClose writes "V" and closes, which stops the watchdog.
	MagicClose() error
}

// File is the real device.
type File struct{ f *os.File }

// Open opens the watchdog device; most drivers start the watchdog now.
func Open(path string) (*File, error) {
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return nil, err
	}
	return &File{f: f}, nil
}

// SetTimeout implements Device. The driver may round it; WDIOC_SETTIMEOUT returns the value in effect.
func (d *File) SetTimeout(seconds int) error {
	return unix.IoctlSetPointerInt(int(d.f.Fd()), unix.WDIOC_SETTIMEOUT, seconds)
}

// Keepalive implements Device. Writing any byte but "V" feeds the watchdog (WDIOC_KEEPALIVE is optional for drivers).
func (d *File) Keepalive() error {
	_, err := d.f.Write([]byte{'\n'})
	return err
}

// Close implements Device.
func (d *File) Close() error { return d.f.Close() }

// MagicClose implements Device.
func (d *File) MagicClose() error {
	_, err := d.f.Write([]byte{'V'})
	if cerr := d.f.Close(); err == nil {
		err = cerr
	}
	return err
}

// Arm sets the timeout, feeds once and closes the device without the magic character, so the watchdog keeps running.
func Arm(dev Device, seconds int) error {
	if seconds < 1 {
		dev.Close()
		return fmt.Errorf("watchdog timeout %d s is not positive", seconds)
	}
	if err := dev.SetTimeout(seconds); err != nil {
		dev.Close()
		return fmt.Errorf("set the watchdog timeout: %w", err)
	}
	if err := dev.Keepalive(); err != nil {
		dev.Close()
		return fmt.Errorf("feed the watchdog: %w", err)
	}
	return dev.Close()
}
