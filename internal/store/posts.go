package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/hightogether/geekhack-cli/internal/model"
	"github.com/hightogether/geekhack-cli/internal/parse"
)

// SavePage stores one page of a thread in a single transaction. Known posts are
// left alone unless refresh is set. A post archived in another thread was moved
// by a moderator, and follows it here as an added one.
func (s *Store) SavePage(ctx context.Context, topic model.Topic, posts []model.Post, refresh bool) (added, updated int, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		added, updated = 0, 0
		_, err := tx.ExecContext(ctx, `
			INSERT INTO topics (id, board_id, board_name, title, starter_id, starter_name, first_seen_at, last_run_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (id) DO UPDATE SET
				board_id = excluded.board_id, board_name = excluded.board_name,
				title = excluded.title, last_run_at = excluded.last_run_at,
				starter_id = CASE WHEN excluded.starter_name = '' THEN starter_id ELSE excluded.starter_id END,
				starter_name = CASE WHEN excluded.starter_name = '' THEN starter_name ELSE excluded.starter_name END`,
			topic.ID, topic.BoardID, topic.BoardName, topic.Title, topic.StarterID, topic.StarterName, now(), now())
		if err != nil {
			return err
		}
		for _, p := range posts {
			known, err := exists(ctx, tx, topic.ID, p.ID)
			if err != nil {
				return err
			}
			if known && !refresh {
				// Deleting a post renumbers the later ones.
				if _, err := tx.ExecContext(ctx, "UPDATE posts SET reply_number = ? WHERE id = ? AND reply_number <> ?",
					p.ReplyNumber, p.ID, p.ReplyNumber); err != nil {
					return err
				}
				continue
			}
			if err := savePost(ctx, tx, p); err != nil {
				return err
			}
			if known {
				updated++
			} else {
				added++
			}
		}
		return nil
	})
	return added, updated, err
}

type querier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func exists(ctx context.Context, q querier, topicID, postID int64) (bool, error) {
	var found bool
	err := q.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM posts WHERE id = ? AND topic_id = ?)", postID, topicID).Scan(&found)
	return found, err
}

// savePost adds a post, or replaces it and keeps the previous version.
func savePost(ctx context.Context, tx *sql.Tx, p model.Post) error {
	if err := keepRevision(ctx, tx, p); err != nil {
		return err
	}
	var edited any
	if p.EditedAt != nil {
		edited = p.EditedAt.UTC().Format(timeLayout)
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO posts (id, topic_id, reply_number, author_id, author, is_starter, subject,
			posted_at, posted_at_raw, edited_at, edited_raw, raw_html, body_html, body_text,
			search_subject, search_text)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET
			topic_id = excluded.topic_id, reply_number = excluded.reply_number,
			author_id = excluded.author_id, author = excluded.author, is_starter = excluded.is_starter,
			subject = excluded.subject, posted_at = excluded.posted_at, posted_at_raw = excluded.posted_at_raw,
			edited_at = excluded.edited_at, edited_raw = excluded.edited_raw, raw_html = excluded.raw_html,
			body_html = excluded.body_html, body_text = excluded.body_text,
			search_subject = excluded.search_subject, search_text = excluded.search_text`,
		p.ID, p.TopicID, p.ReplyNumber, p.AuthorID, p.Author, p.IsStarter, p.Subject,
		p.PostedAt.UTC().Format(timeLayout), p.PostedAtRaw, edited, p.EditedRaw, p.RawHTML, p.BodyHTML, p.BodyText,
		searchSubject(p.ReplyNumber, p.Subject), parse.SearchText(p.BodyHTML))
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM post_files WHERE post_id = ?", p.ID); err != nil {
		return err
	}
	for i, f := range p.Files {
		var id int64
		err := tx.QueryRowContext(ctx, `
			INSERT INTO files (url, kind, attach_id, name) VALUES (?, ?, ?, ?)
			ON CONFLICT (url) DO UPDATE SET name = CASE WHEN excluded.name = '' THEN name ELSE excluded.name END
			RETURNING id`, f.URL, f.Kind, f.AttachID, f.Name).Scan(&id)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO post_files (post_id, file_id, position) VALUES (?, ?, ?)", p.ID, id, i); err != nil {
			return err
		}
	}
	return nil
}

// HasPost reports whether a post is already archived in a topic.
func (s *Store) HasPost(ctx context.Context, topicID, postID int64) (bool, error) {
	return exists(ctx, s.db, topicID, postID)
}

// ReplyNumber returns the reply number saved for a post of a topic, if it is
// archived.
func (s *Store) ReplyNumber(ctx context.Context, topicID, postID int64) (int, bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, "SELECT reply_number FROM posts WHERE id = ? AND topic_id = ?", postID, topicID).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return n, err == nil, err
}

// Complete reports whether the last run left every post of a topic archived.
func (s *Store) Complete(ctx context.Context, topicID int64) (bool, error) {
	var complete bool
	err := s.db.QueryRowContext(ctx, "SELECT complete FROM topics WHERE id = ?", topicID).Scan(&complete)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return complete, err
}

// LastReplyNumber returns the highest reply number saved for a topic, or 0.
func (s *Store) LastReplyNumber(ctx context.Context, topicID int64) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, "SELECT COALESCE(MAX(reply_number), 0) FROM posts WHERE topic_id = ?", topicID).Scan(&n)
	return n, err
}

// CountPosts returns how many posts of a topic are archived.
func (s *Store) CountPosts(ctx context.Context, topicID int64) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM posts WHERE topic_id = ?", topicID).Scan(&n)
	return n, err
}

// CountMissing returns how many of the posts written at the given times are not
// archived in a topic. Posts written in the same second are told apart by their
// number.
func (s *Store) CountMissing(ctx context.Context, topicID int64, written []time.Time) (int, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT posted_at, COUNT(*) FROM posts WHERE topic_id = ? GROUP BY posted_at", topicID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	archived := map[string]int{}
	for rows.Next() {
		var at string
		var n int
		if err := rows.Scan(&at, &n); err != nil {
			return 0, err
		}
		archived[at] = n
	}
	missing := 0
	for _, t := range written {
		at := t.UTC().Format(timeLayout)
		if archived[at] == 0 {
			missing++
			continue
		}
		archived[at]--
	}
	return missing, rows.Err()
}

// FinishTopic records the outcome of an archive run.
func (s *Store) FinishTopic(ctx context.Context, topicID int64, complete bool, onForum int) error {
	_, err := s.db.ExecContext(ctx, "UPDATE topics SET complete = ?, posts_on_forum = ?, last_run_at = ? WHERE id = ?",
		complete, onForum, now(), topicID)
	return err
}

// ErrNoTopic means the topic has not been archived.
var ErrNoTopic = errors.New("topic is not in the archive")

// Topic returns an archived topic.
func (s *Store) Topic(ctx context.Context, id int64) (model.Topic, error) {
	t := model.Topic{ID: id}
	err := s.db.QueryRowContext(ctx, "SELECT board_id, board_name, title, starter_id, starter_name FROM topics WHERE id = ?", id).
		Scan(&t.BoardID, &t.BoardName, &t.Title, &t.StarterID, &t.StarterName)
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrNoTopic
	}
	return t, err
}

// Posts returns the archived posts of a topic, oldest first, without raw HTML.
func (s *Store) Posts(ctx context.Context, topicID int64) ([]model.Post, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, reply_number, author_id, author, is_starter, subject, posted_at, posted_at_raw,
			edited_at, edited_raw, body_html, body_text
		FROM posts WHERE topic_id = ? ORDER BY posted_at, id`, topicID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var posts []model.Post
	for rows.Next() {
		p := model.Post{TopicID: topicID}
		var posted string
		var edited sql.NullString
		err := rows.Scan(&p.ID, &p.ReplyNumber, &p.AuthorID, &p.Author, &p.IsStarter, &p.Subject, &posted, &p.PostedAtRaw,
			&edited, &p.EditedRaw, &p.BodyHTML, &p.BodyText)
		if err != nil {
			return nil, err
		}
		if p.PostedAt, err = time.Parse(timeLayout, posted); err != nil {
			return nil, err
		}
		if edited.Valid {
			t, err := time.Parse(timeLayout, edited.String)
			if err != nil {
				return nil, err
			}
			p.EditedAt = &t
		}
		posts = append(posts, p)
	}
	return posts, rows.Err()
}
