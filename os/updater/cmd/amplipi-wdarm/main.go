// Command amplipi-wdarm arms the hardware watchdog and exits without stopping it. The initramfs runs it on a trial boot
// (os/initramfs/trial.sh), so a hang before the updater starts resets the machine into the committed slot.
//
//	amplipi-wdarm [SECONDS]   (default 300)
package main

import (
	"fmt"
	"os"
	"strconv"

	"github.com/studcavity/AmpliPi/os/updater/wdt"
)

func main() {
	if err := run(os.Args[1:], wdt.Path); err != nil {
		fmt.Fprintln(os.Stderr, "amplipi-wdarm:", err)
		os.Exit(1)
	}
}

func run(args []string, path string) error {
	seconds := 300
	if len(args) > 1 {
		return fmt.Errorf("usage: amplipi-wdarm [SECONDS]")
	}
	if len(args) == 1 {
		n, err := strconv.Atoi(args[0])
		if err != nil || n < 1 || n > 86400 {
			return fmt.Errorf("bad timeout %q (1 to 86400 seconds)", args[0])
		}
		seconds = n
	}
	d, err := wdt.Open(path)
	if err != nil {
		return err
	}
	return wdt.Arm(d, seconds)
}
