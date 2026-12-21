package cli

import (
	"context"
	"strings"
	"testing"
)

func TestParseTopic(t *testing.T) {
	for _, arg := range []string{
		"114105",
		"https://geekhack.org/index.php?topic=114105.0",
		"geekhack.org/index.php?topic=114105.msg3078743#msg3078743",
		"https://www.geekhack.org/index.php?PHPSESSID=abc&topic=114105.50",
	} {
		if id, err := parseTopic(arg); err != nil || id != 114105 {
			t.Errorf("%q = %d, %v", arg, id, err)
		}
	}
	for _, arg := range []string{"", "0", "-3", "abc", "https://example.com/index.php?topic=1.0", "https://geekhack.org/index.php?board=70.0"} {
		if _, err := parseTopic(arg); err == nil {
			t.Errorf("%q accepted", arg)
		}
	}
}

func TestUsageAndOutputStreams(t *testing.T) {
	cases := []struct {
		args []string
		code int
	}{
		{nil, exitUsage},
		{[]string{"post"}, exitUsage},
		{[]string{"archive"}, exitUsage},
		{[]string{"archive", "1", "--format", "xml"}, exitUsage},
		{[]string{"archive", "1", "--output", "f"}, exitUsage},
		{[]string{"version", "--json"}, exitOK},
		{[]string{"help"}, exitOK},
	}
	for _, c := range cases {
		var stdout, stderr strings.Builder
		if code := Run(context.Background(), c.args, &stdout, &stderr); code != c.code {
			t.Errorf("%v: code %d, stderr %q", c.args, code, stderr.String())
		}
		if (c.code == exitOK) == (stdout.Len() == 0) || (c.code == exitOK) != (stderr.Len() == 0) {
			t.Errorf("%v: stdout %q stderr %q", c.args, stdout.String(), stderr.String())
		}
	}
}
