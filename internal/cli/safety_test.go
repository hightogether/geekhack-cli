package cli

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hightogether/geekhack-cli/internal/archive"
	"github.com/hightogether/geekhack-cli/internal/model"
	"github.com/hightogether/geekhack-cli/internal/newtopics"
	"github.com/hightogether/geekhack-cli/internal/store"
	"github.com/hightogether/geekhack-cli/internal/ui"
	"github.com/hightogether/geekhack-cli/internal/watch"
)

// hostile is text a forum member could write to take over a terminal.
const hostile = "evil\x1b[2J\x1b]0;x\x07\r\u009b31m\u202e"

// wantClean checks that printed text holds none of hostile's tricks.
func wantClean(t *testing.T, what, out string) {
	t.Helper()
	if !strings.Contains(out, "evil") {
		t.Errorf("%s: text is missing: %q", what, out)
	}
	if strings.ContainsAny(out, "\x1b\x07\r\u009b\u202e") {
		t.Errorf("%s: control characters printed: %q", what, out)
	}
}

func TestForumTextIsCleaned(t *testing.T) {
	var archived strings.Builder
	result := archiveResult{Summary: &archive.Summary{
		Topic:       model.Topic{ID: 1, Title: hostile},
		FilesFailed: []archive.Failure{{PostID: 2, URL: hostile, Error: hostile}},
	}, DataDir: "data"}
	if err := printResult(&archived, ui.Style{}, result); err != nil {
		t.Fatal(err)
	}
	wantClean(t, "archive", archived.String())

	var log strings.Builder
	(&ui.Console{Stream: ui.Stream{Writer: &log}}).Fail(hostile + ": " + hostile + "\nsecond line")
	wantClean(t, "progress", log.String())
	if strings.Count(log.String(), "\n") != 1 {
		t.Errorf("a message took several lines: %q", log.String())
	}

	var report strings.Builder
	err := printReport(&report, ui.Style{}, watchReport{Checked: 2, Failed: 1, Topics: []watch.Result{
		{TopicID: 1, Title: hostile, FirstPostEdited: &watch.Edit{Changes: []string{"text changed"}, URL: hostile},
			NewPosts: []watch.Post{{Author: hostile, Excerpt: hostile, URL: hostile}}},
		{TopicID: 2, Error: hostile},
	}})
	if err != nil {
		t.Fatal(err)
	}
	wantClean(t, "watch", report.String())

	var boards strings.Builder
	err = printNew(&boards, ui.Style{}, newReport{Boards: []newtopics.Result{
		{Name: "Group Buys", Topics: []model.NewTopic{{Title: hostile, Author: hostile, URL: hostile}}},
		{Name: "Interest Checks", Error: hostile},
	}})
	if err != nil {
		t.Fatal(err)
	}
	wantClean(t, "new", boards.String())

	var list strings.Builder
	if err := printWatches(&list, ui.Style{}, []store.Watch{{TopicID: 1, Title: hostile, LastError: hostile}}); err != nil {
		t.Fatal(err)
	}
	wantClean(t, "watch list", list.String())
}

func TestSearchCleansForumText(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	post := model.Post{ID: 2, TopicID: 1, Author: hostile, Subject: hostile,
		BodyHTML: "needle " + hostile, PostedAt: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)}
	_, _, err = s.SavePage(ctx, model.Topic{ID: 1, Title: hostile, BoardID: 70}, []model.Post{post}, false)
	if err := errors.Join(err, s.Close()); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{{"needle"}, {"needle", "--json"}} {
		var stdout, stderr strings.Builder
		if code := Run(ctx, append([]string{"search", "--data-dir", dir}, args...), &stdout, &stderr); code != exitOK {
			t.Fatalf("%v: code %d, %s", args, code, stderr.String())
		}
		wantClean(t, strings.Join(args, " "), stdout.String())
	}
}

func TestJSONKeepsValues(t *testing.T) {
	var out strings.Builder
	want := "a\x7f\u009b\u202e\x1bz"
	if err := writeJSON(&out, want); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := json.Unmarshal([]byte(out.String()), &got); err != nil || got != want {
		t.Errorf("%q decodes to %q, %v", out.String(), got, err)
	}
	if strings.ContainsAny(out.String(), "\x7f\u009b\u202e\x1b") {
		t.Errorf("not escaped: %q", out.String())
	}
}
