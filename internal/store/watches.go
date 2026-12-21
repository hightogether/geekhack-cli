package store

import (
	"context"
	"errors"
	"strings"
	"time"
)

const schemaWatches = `
CREATE TABLE watches (
	topic_id          INTEGER PRIMARY KEY REFERENCES topics(id),
	op_only           INTEGER NOT NULL,
	added_at          TEXT NOT NULL,
	last_seen_post_id INTEGER NOT NULL,
	first_post_id     INTEGER NOT NULL,
	first_subject     TEXT NOT NULL,
	first_text        TEXT NOT NULL,
	first_files       TEXT NOT NULL,
	first_edited      TEXT NOT NULL,
	last_checked_at   TEXT NOT NULL,
	last_error        TEXT NOT NULL DEFAULT ''
);
`

// ErrNotWatched means the topic is not being watched.
var ErrNotWatched = errors.New("topic is not being watched")

// FirstPost is the opening post as it was last shown to the user.
type FirstPost struct {
	ID      int64
	Subject string
	Text    string
	Files   []string
	Edited  string
}

// Watch is a followed topic.
type Watch struct {
	TopicID       int64     `json:"topic_id"`
	Title         string    `json:"title"`
	OPOnly        bool      `json:"op_only"`
	AddedAt       string    `json:"added_at"`
	LastCheckedAt string    `json:"last_checked_at"`
	LastError     string    `json:"last_error,omitempty"`
	LastSeenPost  int64     `json:"-"`
	First         FirstPost `json:"-"`
}

// Watches lists the followed topics in the order they were added.
func (s *Store) Watches(ctx context.Context) ([]Watch, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT w.topic_id, t.title, w.op_only, w.added_at, w.last_checked_at, w.last_error, w.last_seen_post_id,
			w.first_post_id, w.first_subject, w.first_text, w.first_files, w.first_edited
		FROM watches w JOIN topics t ON t.id = w.topic_id
		ORDER BY w.added_at, w.topic_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	watches := []Watch{}
	for rows.Next() {
		var w Watch
		var files string
		err := rows.Scan(&w.TopicID, &w.Title, &w.OPOnly, &w.AddedAt, &w.LastCheckedAt, &w.LastError, &w.LastSeenPost,
			&w.First.ID, &w.First.Subject, &w.First.Text, &files, &w.First.Edited)
		if err != nil {
			return nil, err
		}
		if files != "" {
			w.First.Files = strings.Split(files, "\n")
		}
		watches = append(watches, w)
	}
	return watches, rows.Err()
}

// AddWatch starts following an archived topic. Everything archived so far
// counts as seen.
func (s *Store) AddWatch(ctx context.Context, topicID int64, opOnly bool, first FirstPost) error {
	stamp := now()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO watches (topic_id, op_only, added_at, last_seen_post_id, first_post_id, first_subject,
			first_text, first_files, first_edited, last_checked_at)
		VALUES (?, ?, ?, (SELECT COALESCE(MAX(id), 0) FROM posts WHERE topic_id = ?), ?, ?, ?, ?, ?, ?)`,
		topicID, opOnly, stamp, topicID, first.ID, first.Subject, first.Text, strings.Join(first.Files, "\n"), first.Edited, stamp)
	return err
}

// SetWatchOPOnly changes whose posts a watch reports.
func (s *Store) SetWatchOPOnly(ctx context.Context, topicID int64, opOnly bool) error {
	return s.changeWatch(ctx, "UPDATE watches SET op_only = ? WHERE topic_id = ?", opOnly, topicID)
}

// RemoveWatch stops following a topic. The archive is kept.
func (s *Store) RemoveWatch(ctx context.Context, topicID int64) error {
	return s.changeWatch(ctx, "DELETE FROM watches WHERE topic_id = ?", topicID)
}

// MarkSeen records what the user has been shown.
func (s *Store) MarkSeen(ctx context.Context, topicID, lastPost int64, first FirstPost) error {
	return s.changeWatch(ctx, `
		UPDATE watches SET last_seen_post_id = ?, first_post_id = ?, first_subject = ?, first_text = ?,
			first_files = ?, first_edited = ?, last_checked_at = ?, last_error = ''
		WHERE topic_id = ?`,
		lastPost, first.ID, first.Subject, first.Text, strings.Join(first.Files, "\n"), first.Edited, now(), topicID)
}

// SetWatchError records a failed check.
func (s *Store) SetWatchError(ctx context.Context, topicID int64, message string) error {
	return s.changeWatch(ctx, "UPDATE watches SET last_error = ?, last_checked_at = ? WHERE topic_id = ?",
		message, now(), topicID)
}

func (s *Store) changeWatch(ctx context.Context, query string, args ...any) error {
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		err = ErrNotWatched
	}
	return err
}

// NewPost is a post that arrived after the last check.
type NewPost struct {
	ID        int64
	Author    string
	IsStarter bool
	PostedAt  time.Time
	Text      string // without quotes when the author wrote something
}

// PostsAfter returns the posts of a topic newer than a post ID, oldest first.
// The forum gives IDs in the order messages are written.
func (s *Store) PostsAfter(ctx context.Context, topicID, postID int64) ([]NewPost, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, author, is_starter, posted_at, search_text, body_text
		FROM posts WHERE topic_id = ? AND id > ? ORDER BY id`, topicID, postID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var posts []NewPost
	for rows.Next() {
		var p NewPost
		var posted, body string
		var text string
		if err := rows.Scan(&p.ID, &p.Author, &p.IsStarter, &posted, &text, &body); err != nil {
			return nil, err
		}
		if p.PostedAt, err = time.Parse(timeLayout, posted); err != nil {
			return nil, err
		}
		if p.Text = text; p.Text == "" {
			p.Text = body
		}
		posts = append(posts, p)
	}
	return posts, rows.Err()
}
