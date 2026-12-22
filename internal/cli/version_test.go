package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestVersionIsTheSameEverywhere(t *testing.T) {
	previous := version
	version = "1.2.3"
	t.Cleanup(func() { version = previous })

	for want, args := range map[string][]string{
		"ghk 1.2.3\n":        {"version"},
		`"version": "1.2.3"`: {"version", "--json"},
	} {
		var stdout, stderr bytes.Buffer
		if code := Run(t.Context(), args, &stdout, &stderr); code != exitOK {
			t.Fatalf("%v: exit code %d, stderr %q", args, code, stderr.String())
		}
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("%v printed %q, want %q", args, stdout.String(), want)
		}
	}
	if got := userAgent(); !strings.HasPrefix(got, "ghk/1.2.3 (+https://") {
		t.Errorf("User-Agent is %q", got)
	}
}
