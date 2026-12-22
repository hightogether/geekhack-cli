package cli

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hightogether/geekhack-cli/internal/forum"
	"github.com/hightogether/geekhack-cli/internal/model"
	"github.com/hightogether/geekhack-cli/internal/parse"
	"github.com/hightogether/geekhack-cli/internal/store"
	"github.com/hightogether/geekhack-cli/internal/watch"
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
		{[]string{"search"}, exitUsage},
		{[]string{"search", "x", "--limit", "0"}, exitUsage},
		{[]string{"search", "x", "--topic", "abc"}, exitUsage},
		{[]string{"search", "x", "--data-dir", t.TempDir()}, exitError},
		{[]string{"watch", "nope"}, exitUsage},
		{[]string{"watch", "add"}, exitUsage},
		{[]string{"watch", "--op"}, exitUsage},
		{[]string{"watch", "list", "1"}, exitUsage},
		{[]string{"watch", "list", "--data-dir", t.TempDir()}, exitOK},
		{[]string{"watch", "--data-dir", t.TempDir()}, exitOK},
		{[]string{"watch", "remove", "1", "--data-dir", t.TempDir()}, exitError},
		{[]string{"new", "extra"}, exitUsage},
		{[]string{"new", "--board", "x"}, exitUsage},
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

func TestSearchCommand(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	post := model.Post{ID: 2, TopicID: 1, Author: "maker", IsStarter: true, Subject: "Hi",
		BodyHTML: "Now with -dashes and &quot;quotes&quot;", PostedAt: time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)}
	_, _, err = s.SavePage(ctx, model.Topic{ID: 1, Title: "A thread", BoardID: 70}, []model.Post{post}, false)
	if err := errors.Join(err, s.Close()); err != nil {
		t.Fatal(err)
	}

	for want, args := range map[string][]string{
		"A thread\nmaker (starter) · 2026-01-02\n":         {"dashes"},
		"https://geekhack.org/index.php?topic=1.msg2#msg2": {"--op", "--", "-dashes", `"quotes`},
		`"post_id": 2`:  {"quotes", "--json"},
		"No matches.\n": {"absent"},
		"[]\n":          {"--json", "--", "---"},
	} {
		var stdout, stderr strings.Builder
		args = append([]string{"search", "--data-dir", dir}, args...)
		if code := Run(ctx, args, &stdout, &stderr); code != exitOK || !strings.Contains(stdout.String(), want) || stderr.Len() != 0 {
			t.Errorf("%q: code %d, stdout %q, stderr %q", args, code, stdout.String(), stderr.String())
		}
	}
}

func TestWatchExitCodes(t *testing.T) {
	failed := func(errs ...error) []watch.Result {
		var results []watch.Result
		for _, err := range errs {
			results = append(results, watch.Result{Err: err})
		}
		return results
	}
	for name, c := range map[string]struct {
		results []watch.Result
		code    int
	}{
		"all fine":       {failed(nil, nil), exitOK},
		"one failed":     {failed(nil, forum.ErrNetwork), exitNetwork},
		"same failure":   {failed(parse.ErrNotAccessible, parse.ErrNotAccessible), exitNotFound},
		"mixed failures": {failed(forum.ErrNetwork, parse.ErrNotAccessible), exitError},
	} {
		err := watchError(c.results)
		code := exitOK
		if err != nil {
			code = exitCode(context.Background(), err)
		}
		if code != c.code {
			t.Errorf("%s: code %d, %v", name, code, err)
		}
	}
}
