package main

import "testing"

func TestArgs(t *testing.T) {
	for _, bad := range [][]string{{"0"}, {"x"}, {"90000"}, {"1", "2"}} {
		if run(bad, "/nonexistent/watchdog") == nil {
			t.Errorf("%v accepted", bad)
		}
	}
	// a missing device is an error (the caller, trial.sh, logs it and goes on)
	if run(nil, "/nonexistent/watchdog") == nil {
		t.Error("missing device accepted")
	}
}
