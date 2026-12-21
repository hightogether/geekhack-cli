package cli

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hightogether/geekhack-cli/internal/model"
	"github.com/hightogether/geekhack-cli/internal/store"
	"github.com/hightogether/geekhack-cli/internal/ui"
	"github.com/hightogether/geekhack-cli/internal/watch"
)

var colorCodes = regexp.MustCompile("\x1b\\[[0-9;]*m")

// runColored runs a command as if both outputs were terminals.
func runColored(args ...string) (stdout, stderr string, code int) {
	var out, errs strings.Builder
	color := ui.Style{Color: true}
	code = run(context.Background(), args, ui.Stream{Writer: &out, Style: color}, ui.Stream{Writer: &errs, Style: color})
	return out.String(), errs.String(), code
}

func searchableArchive(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	s, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	post := model.Post{ID: 2, TopicID: 1, Author: "maker", IsStarter: true, Subject: "Hi",
		BodyHTML: "The [old] solenoid [solenoid fund]", PostedAt: time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)}
	_, _, err = s.SavePage(ctx, model.Topic{ID: 1, Title: "A thread", BoardID: 70}, []model.Post{post}, false)
	if err := errors.Join(err, s.Close()); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestSearchColors(t *testing.T) {
	dir := searchableArchive(t)
	match := "\x1b[1;4msolenoid\x1b[0m"
	colored, _, code := runColored("search", "solenoid", "--data-dir", dir)
	// The brackets of the message stay, and only the matches are highlighted.
	want := "The [old] " + match + " [" + match + " fund]"
	if code != exitOK || !strings.Contains(colored, want) || !strings.Contains(colored, "\x1b[1mA thread\x1b[0m") {
		t.Errorf("code %d, stdout %q", code, colored)
	}

	var plain, errs strings.Builder
	Run(context.Background(), []string{"search", "solenoid", "--data-dir", dir}, &plain, &errs)
	if !strings.Contains(plain.String(), "The [old] [solenoid] [[solenoid] fund]") || strings.Contains(plain.String(), "\x1b") {
		t.Errorf("plain: %q", plain.String())
	}
	// Color adds to the text and, apart from the match brackets, changes nothing.
	unmarked := colorCodes.ReplaceAllString(strings.ReplaceAll(colored, match, "[solenoid]"), "")
	if unmarked != plain.String() {
		t.Errorf("colored says %q, plain says %q", unmarked, plain.String())
	}

	if json, _, _ := runColored("search", "solenoid", "--json", "--data-dir", dir); strings.Contains(json, "\x1b") ||
		!strings.Contains(json, `"snippet": "The [old] [solenoid] [[solenoid] fund]"`) {
		t.Errorf("json: %q", json)
	}
}

func TestReportColors(t *testing.T) {
	report := watchReport{Checked: 2, Failed: 1, Topics: []watch.Result{
		{TopicID: 1, Title: "A thread", FirstPostEdited: &watch.Edit{Changes: []string{"text changed"}},
			NewPosts: []watch.Post{{Author: "maker", IsStarter: true, Excerpt: "news"}}},
		{TopicID: 2, Error: "request failed"},
	}}
	var plain, colored strings.Builder
	if err := errors.Join(printReport(&plain, ui.Style{}, report), printReport(&colored, ui.Style{Color: true}, report)); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"\x1b[1;33mFIRST POST EDITED", "\x1b[1;32m1 new post", "\x1b[31mFAILED", "\x1b[1;35mmaker"} {
		if !strings.Contains(colored.String(), want) {
			t.Errorf("%q missing in %q", want, colored.String())
		}
	}
	if got := colorCodes.ReplaceAllString(colored.String(), ""); got != plain.String() {
		t.Errorf("colored says %q, plain says %q", got, plain.String())
	}
}

func TestNoColorFlag(t *testing.T) {
	for _, args := range [][]string{
		{"version", "--no-color"},
		{"--no-color", "help"},
		{"watch", "--no-color", "--data-dir", t.TempDir()},
		{"watch", "list", "--no-color", "--data-dir", t.TempDir()},
	} {
		var stdout, stderr strings.Builder
		if code := Run(context.Background(), args, &stdout, &stderr); code != exitOK {
			t.Errorf("%v: code %d, %s", args, code, stderr.String())
		}
	}
	if rest, off := takeNoColor([]string{"search", "--", "--no-color"}); off || len(rest) != 3 {
		t.Errorf("text after -- was taken as a flag: %v", rest)
	}
	if _, stderr, code := runColored("search"); code != exitUsage || !strings.HasPrefix(stderr, "\x1b[31mghk:\x1b[0m ") {
		t.Errorf("code %d, stderr %q", code, stderr)
	}
}
