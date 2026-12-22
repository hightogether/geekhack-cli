package newtopics

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/hightogether/geekhack-cli/internal/forum"
	"github.com/hightogether/geekhack-cli/internal/parse"
	"github.com/hightogether/geekhack-cli/internal/store"
)

// fakeForum serves the feeds of boards of anonymous threads, without any network.
type fakeForum struct {
	boards   map[int][]int // thread IDs; a negative one is a "moved" notice
	fail     map[int]error
	requests []string
}

func (f *fakeForum) Page(_ context.Context, url string) ([]byte, error) {
	f.requests = append(f.requests, url)
	var board, limit int
	if _, err := fmt.Sscanf(url[strings.Index(url, "board="):], "board=%d;limit=%d", &board, &limit); err != nil {
		return nil, err
	}
	if err := f.fail[board]; err != nil {
		return nil, err
	}
	ids := slices.Clone(f.boards[board])
	slices.SortFunc(ids, func(a, b int) int { return max(b, -b) - max(a, -a) })
	var b strings.Builder
	b.WriteString(`<smf:xml-feed xmlns:smf="x">`)
	for _, id := range ids[:min(limit, len(ids))] {
		subject := "Thread"
		if id < 0 {
			id, subject = -id, "MOVED: Thread"
		}
		fmt.Fprintf(&b, `<article><time>Sat, 07 August 2021, 02:19:44</time><topic>%d</topic>`+
			`<subject>%s</subject><poster><name>member</name></poster></article>`, id, subject)
	}
	b.WriteString(`</smf:xml-feed>`)
	return []byte(b.String()), nil
}

func span(from, to int) []int {
	var ids []int
	for id := from; id <= to; id++ {
		ids = append(ids, id)
	}
	return ids
}

func setup(t *testing.T, f *fakeForum) *Checker {
	t.Helper()
	s, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return &Checker{Fetcher: f, Store: s}
}

var gb = Boards[:1]

// check runs one check of the Group Buys board and marks it as seen.
func check(t *testing.T, c *Checker) Result {
	t.Helper()
	results, err := c.Check(context.Background(), gb)
	if err != nil || results[0].Err != nil {
		t.Fatal(err, results)
	}
	if err := c.Seen(context.Background(), results); err != nil {
		t.Fatal(err)
	}
	return results[0]
}

func ids(r Result) []int {
	got := []int{}
	for _, t := range r.Topics {
		got = append(got, int(t.ID))
	}
	return got
}

func TestNewThreads(t *testing.T) {
	f := &fakeForum{boards: map[int][]int{70: span(101, 200)}}
	c := setup(t, f)

	r := check(t, c)
	if !r.FirstRun || !slices.Equal(ids(r), []int{200, 199, 198, 197, 196}) {
		t.Fatalf("first run: %+v", r)
	}
	f.requests = nil
	if r := check(t, c); r.FirstRun || len(r.Topics) != 0 || r.LastChecked == "" || len(f.requests) != 1 {
		t.Fatalf("announced twice: %+v %v", r, f.requests)
	}

	f.boards[70] = append(f.boards[70], 201, 202, -203)
	if r := check(t, c); !slices.Equal(ids(r), []int{202, 201}) || r.MayHaveMissed || r.Topics[0].MovedHere {
		t.Fatalf("new threads: %+v", r)
	}
}

func TestNotSeenUntilShown(t *testing.T) {
	f := &fakeForum{boards: map[int][]int{70: span(101, 110)}}
	c := setup(t, f)
	check(t, c)
	f.boards[70] = span(101, 111)
	if _, err := c.Check(context.Background(), gb); err != nil {
		t.Fatal(err)
	}
	if r := check(t, c); !slices.Equal(ids(r), []int{111}) {
		t.Fatalf("%+v", r)
	}
}

func TestMovedAndDeleted(t *testing.T) {
	f := &fakeForum{boards: map[int][]int{70: span(101, 200)}}
	f.boards[70] = slices.DeleteFunc(f.boards[70], func(id int) bool { return id == 180 })
	c := setup(t, f)
	check(t, c)

	// An old thread is moved into the board.
	f.boards[70] = append(f.boards[70], 180)
	if r := check(t, c); !slices.Equal(ids(r), []int{180}) || !r.Topics[0].MovedHere {
		t.Fatalf("moved here: %+v", r)
	}
	// Deleting threads brings older ones into the list; they are not new.
	f.boards[70] = slices.DeleteFunc(f.boards[70], func(id int) bool { return id > 190 })
	if r := check(t, c); len(r.Topics) != 0 {
		t.Fatalf("after deletions: %+v", r)
	}
}

func TestLongAbsence(t *testing.T) {
	f := &fakeForum{boards: map[int][]int{70: span(1, 100)}}
	c := setup(t, f)
	check(t, c)

	f.boards[70], f.requests = span(1, 200), nil
	if r := check(t, c); len(r.Topics) != 100 || r.MayHaveMissed || len(f.requests) != 2 {
		t.Fatalf("covered by the longer list: %d %v %v", len(r.Topics), r.MayHaveMissed, f.requests)
	}

	f.boards[70] = span(1, 600)
	if r := check(t, c); len(r.Topics) != maxLimit || !r.MayHaveMissed {
		t.Fatalf("beyond the longer list: %d %v", len(r.Topics), r.MayHaveMissed)
	}
}

func TestFailures(t *testing.T) {
	f := &fakeForum{boards: map[int][]int{70: span(1, 3), 132: span(4, 6)}, fail: map[int]error{70: forum.ErrNetwork}}
	c := setup(t, f)
	results, err := c.Check(context.Background(), Boards)
	if err != nil || len(results) != 2 || !errors.Is(results[0].Err, forum.ErrNetwork) || len(results[1].Topics) != 3 {
		t.Fatal(err, results)
	}
	if err := c.Seen(context.Background(), results); err != nil {
		t.Fatal(err)
	}
	// The failed board was not marked.
	f.fail = nil
	if r := check(t, c); !r.FirstRun {
		t.Fatalf("%+v", r)
	}

	f.fail, f.requests = map[int]error{70: parse.ErrBlocked}, nil
	results, err = c.Check(context.Background(), Boards)
	if !errors.Is(err, parse.ErrBlocked) || len(results) != 1 || len(f.requests) != 1 {
		t.Fatalf("a block must stop everything: %v %+v %v", err, results, f.requests)
	}
}
