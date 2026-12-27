package wdt

import (
	"errors"
	"reflect"
	"testing"
)

type fake struct {
	calls  []string
	failOn string
}

func (f *fake) rec(s string) error {
	f.calls = append(f.calls, s)
	if f.failOn == s {
		return errors.New("boom")
	}
	return nil
}
func (f *fake) SetTimeout(n int) error { return f.rec("timeout") }
func (f *fake) Keepalive() error       { return f.rec("keepalive") }
func (f *fake) Close() error           { return f.rec("close") }
func (f *fake) MagicClose() error      { return f.rec("magic") }

func TestArmClosesWithoutMagic(t *testing.T) {
	f := &fake{}
	if err := Arm(f, 300); err != nil {
		t.Fatal(err)
	}
	if want := []string{"timeout", "keepalive", "close"}; !reflect.DeepEqual(f.calls, want) {
		t.Fatalf("calls %v, want %v: the watchdog must keep running (no magic close)", f.calls, want)
	}
}

func TestArmErrorsNeverStopTheWatchdog(t *testing.T) {
	for _, on := range []string{"timeout", "keepalive"} {
		f := &fake{failOn: on}
		if Arm(f, 300) == nil {
			t.Fatalf("%s failure not reported", on)
		}
		for _, c := range f.calls {
			if c == "magic" {
				t.Fatal("magic close after a failure")
			}
		}
	}
	if Arm(&fake{}, 0) == nil {
		t.Fatal("a zero timeout must be refused")
	}
}
