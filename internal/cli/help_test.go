package cli

import (
	"context"
	"strings"
	"testing"
)

func TestHelp(t *testing.T) {
	for want, args := range map[string][]string{
		"Commands:":                           {"help"},
		"ghk <command> [flags]":               {"--help"},
		"ghk search <text>... [flags]":        {"help", "search"},
		"--refresh":                           {"archive", "--help"},
		"ghk watch add <url|topic-id> [--op]": {"watch", "add", "-h"},
		"ghk version [flags]":                 {"help", "version"},
		"ghk new [--board gb|ic] [flags]":     {"help", "new"},
	} {
		var plain, stderr strings.Builder
		code := Run(context.Background(), args, &plain, &stderr)
		if code != exitOK || !strings.Contains(plain.String(), want) || strings.Contains(plain.String(), "\x1b") || stderr.Len() != 0 {
			t.Errorf("%v: code %d, stdout %q, stderr %q", args, code, plain.String(), stderr.String())
		}
		// Color must not move the columns.
		colored, _, _ := runColored(args...)
		if got := colorCodes.ReplaceAllString(colored, ""); got != plain.String() || got == colored {
			t.Errorf("%v: colored help says %q", args, got)
		}
	}
}

func TestUsageErrorsPointToHelp(t *testing.T) {
	for want, args := range map[string][]string{
		"ghk: missing command\nRun 'ghk help' for usage.\n":                              nil,
		"ghk: unknown command \"nope\"\nRun 'ghk help' for usage.\n":                     {"help", "nope"},
		"ghk: --limit must be at least 1\nRun 'ghk help search' for usage.\n":            {"search", "x", "--limit", "0"},
		"ghk: watch add needs exactly one topic\nRun 'ghk help watch' for usage.\n":      {"watch", "add"},
		"ghk: flag provided but not defined: -nope\nRun 'ghk help version' for usage.\n": {"version", "--nope"},
	} {
		var stdout, stderr strings.Builder
		if code := Run(context.Background(), args, &stdout, &stderr); code != exitUsage || stderr.String() != want || stdout.Len() != 0 {
			t.Errorf("%v: code %d, stderr %q", args, code, stderr.String())
		}
	}
}
