package store

import (
	"context"
	"testing"

	"github.com/hightogether/geekhack-cli/internal/model"
)

type revision struct {
	subject, rawHTML, bodyHTML, edited string
	files                              int
}

func revisions(t *testing.T, s *Store, postID int64) []revision {
	t.Helper()
	rows, err := s.db.Query(`
		SELECT subject, raw_html, body_html, edited_raw,
			(SELECT COUNT(*) FROM post_revision_files f WHERE f.revision_id = r.id)
		FROM post_revisions r WHERE post_id = ? ORDER BY id`, postID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var found []revision
	for rows.Next() {
		var r revision
		if err := rows.Scan(&r.subject, &r.rawHTML, &r.bodyHTML, &r.edited, &r.files); err != nil {
			t.Fatal(err)
		}
		found = append(found, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return found
}

func TestEditedPostKeepsItsPreviousVersion(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	topic := model.Topic{ID: 1, Title: "T", BoardID: 70}
	post := testPost(10, 0, "maker", "Prices", "<b>90 USD</b>")
	post.BodyText, post.RawHTML, post.EditedRaw = "90 USD", "raw 90", "yesterday"
	post.Files = []model.FileRef{{URL: "https://img.test/a.png", Kind: model.KindImage}}
	save := func() {
		t.Helper()
		if _, _, err := s.SavePage(ctx, topic, []model.Post{post}, true); err != nil {
			t.Fatal(err)
		}
	}
	save()

	// The post block also holds counters, which change on every visit.
	post.RawHTML = "raw 90, viewed 5 times"
	save()
	if got := revisions(t, s, 10); len(got) != 0 {
		t.Fatalf("not edited: %+v", got)
	}

	post.BodyHTML, post.BodyText, post.RawHTML, post.Files = ".", ".", "raw .", nil
	save()
	save()
	want := revision{"Prices", "raw 90, viewed 5 times", "<b>90 USD</b>", "yesterday", 1}
	if got := revisions(t, s, 10); len(got) != 1 || got[0] != want {
		t.Fatalf("%+v", got)
	}

	post.Subject = "Closed"
	save()
	post.Files = []model.FileRef{{URL: "https://img.test/b.png", Kind: model.KindImage}}
	save()
	if got := revisions(t, s, 10); len(got) != 3 || got[1].subject != "Prices" || got[2].subject != "Closed" {
		t.Fatalf("%+v", got)
	}
}

// A database made by ghk 0.1.0 before revisions existed keeps everything.
func TestUpgradeAddsRevisions(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	current := migrations
	migrations = current[:4]
	old, err := Open(ctx, dir)
	migrations = current
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.db.Exec(`
		INSERT INTO topics (id, board_id, board_name, title, first_seen_at, last_run_at) VALUES (1, 70, 'GB', 'Old', '', '');
		INSERT INTO posts (id, topic_id, reply_number, author_id, author, is_starter, subject, posted_at, posted_at_raw,
			raw_html, body_html, body_text, search_text)
		VALUES (5, 1, 0, 0, 'maker', 1, 'Old', '2021-08-07T07:19:44Z', '', 'raw', 'original', 'original', 'original');`); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}

	s, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	wantIDs(t, s, SearchQuery{Text: "original"}, 5)
	edited := testPost(5, 0, "maker", "Old", "changed")
	edited.BodyText = "changed"
	if _, _, err := s.SavePage(ctx, model.Topic{ID: 1, Title: "Old", BoardID: 70}, []model.Post{edited}, true); err != nil {
		t.Fatal(err)
	}
	if got := revisions(t, s, 5); len(got) != 1 || got[0].bodyHTML != "original" {
		t.Errorf("%+v", got)
	}
}
