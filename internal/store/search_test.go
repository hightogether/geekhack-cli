package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/hightogether/geekhack-cli/internal/model"
)

func testPost(id int64, reply int, author, subject, body string) model.Post {
	return model.Post{ID: id, TopicID: 1, ReplyNumber: reply, Author: author, IsStarter: author == "maker",
		Subject: subject, BodyHTML: body}
}

func hitIDs(t *testing.T, s *Store, q SearchQuery) []int64 {
	t.Helper()
	if q.Limit == 0 {
		q.Limit = 10
	}
	hits, err := s.Search(context.Background(), q)
	if err != nil {
		t.Fatalf("%+v: %v", q, err)
	}
	ids := []int64{}
	for _, h := range hits {
		ids = append(ids, h.PostID)
	}
	return ids
}

func wantIDs(t *testing.T, s *Store, q SearchQuery, want ...int64) {
	t.Helper()
	got := hitIDs(t, s, q)
	if len(got) != len(want) {
		t.Errorf("%+v = %v, want %v", q, got, want)
		return
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%+v = %v, want %v", q, got, want)
			return
		}
	}
}

func TestSearch(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	posts := []model.Post{
		testPost(10, 0, "maker", "Beam keyboard", `The <b>solenoid</b> ships soon. <a href="https://example.test/index">Details</a>`),
		testPost(11, 1, "Reader", "Re: Beam keyboard", `<div class="quoteheader">Quote from: maker</div>`+
			`<blockquote class="bbc_standard_quote">The solenoid ships soon.</blockquote><div class="quotefooter"></div>`+
			`Any "F62-style" news? <a href="https://example.test/index">https://example.test/index</a>`),
		testPost(12, 2, "maker", "Re: Beam keyboard", "Solenoids are in stock"),
	}
	topic := model.Topic{ID: 1, Title: "Beam keyboard", BoardID: 70}
	if _, _, err := s.SavePage(ctx, topic, posts, false); err != nil {
		t.Fatal(err)
	}

	wantIDs(t, s, SearchQuery{Text: "solenoid"}, 12, 10) // quoted text does not count
	wantIDs(t, s, SearchQuery{Text: "soon SOLENOID"}, 10)
	wantIDs(t, s, SearchQuery{Text: "keyboard"}, 10) // not the "Re:" subjects
	wantIDs(t, s, SearchQuery{Text: "index"})        // not addresses
	wantIDs(t, s, SearchQuery{Text: "details"}, 10)
	wantIDs(t, s, SearchQuery{Text: "news", Author: "reader"}, 11)
	wantIDs(t, s, SearchQuery{Text: "solenoid", OPOnly: true, Limit: 1}, 12)
	wantIDs(t, s, SearchQuery{Text: "solenoid", TopicID: 2})

	wantIDs(t, s, SearchQuery{Text: `"F62-style"`}, 11)
	for _, text := range []string{"", `"`, `""`, "-", "--", "*", "(", ")", ":", "^", "{x}", "a:b", `a"b`, "AND", "NEAR(", "search_text:x", "'; DROP TABLE posts;--", "🎹"} {
		hitIDs(t, s, SearchQuery{Text: text})
	}
	wantIDs(t, s, SearchQuery{Text: "solenoid ---"}, 12, 10)

	// The index follows an edited post.
	posts[2].BodyHTML = "Sold out"
	if _, _, err := s.SavePage(ctx, topic, posts, true); err != nil {
		t.Fatal(err)
	}
	wantIDs(t, s, SearchQuery{Text: "solenoid"}, 10)
	wantIDs(t, s, SearchQuery{Text: "sold"}, 12)
	if _, err := s.db.Exec("INSERT INTO posts_fts (posts_fts, rank) VALUES ('integrity-check', 1)"); err != nil {
		t.Error(err)
	}
}

func TestUpgradeFromFirstSchema(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := openDB(filepath.Join(dir, "ghk.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(schemaArchive + `
		PRAGMA user_version = 1;
		INSERT INTO topics (id, board_id, board_name, title, first_seen_at, last_run_at) VALUES (1, 70, 'GB', 'Old', '', '');
		INSERT INTO posts (id, topic_id, reply_number, author_id, author, is_starter, subject, posted_at, posted_at_raw,
			raw_html, body_html, body_text)
		VALUES (5, 1, 0, 0, 'maker', 1, 'Old', '2021-08-07T07:19:44Z', '', 'raw', 'An <i>archived</i> message', 'text');`)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	s, err := OpenExisting(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	wantIDs(t, s, SearchQuery{Text: "archived"}, 5)
	posts, err := s.Posts(ctx, 1)
	if err != nil || len(posts) != 1 || posts[0].BodyText != "text" {
		t.Errorf("posts = %+v, %v", posts, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	// Once upgraded, reading does not wait for a running download.
	writer, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	reader, err := OpenExisting(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	wantIDs(t, reader, SearchQuery{Text: "archived"}, 5)

	if _, err := OpenExisting(ctx, t.TempDir()); !errors.Is(err, ErrNoArchive) {
		t.Errorf("empty folder = %v", err)
	}
}
