package store

import (
	"context"
	"database/sql"
	"slices"

	"github.com/hightogether/geekhack-cli/internal/model"
)

// The versions of a post that a later edit replaced.
const schemaRevisions = `
CREATE TABLE post_revisions (
	id          INTEGER PRIMARY KEY,
	post_id     INTEGER NOT NULL REFERENCES posts(id),
	replaced_at TEXT NOT NULL,
	subject     TEXT NOT NULL,
	edited_at   TEXT,
	edited_raw  TEXT NOT NULL,
	raw_html    TEXT NOT NULL,
	body_html   TEXT NOT NULL,
	body_text   TEXT NOT NULL
);
CREATE INDEX post_revisions_by_post ON post_revisions(post_id);
CREATE TABLE post_revision_files (
	revision_id INTEGER NOT NULL REFERENCES post_revisions(id),
	file_id     INTEGER NOT NULL REFERENCES files(id),
	position    INTEGER NOT NULL,
	PRIMARY KEY (revision_id, file_id)
);
`

// keepRevision copies the saved version of a post before p replaces it, if p
// says something else. The HTML is not compared: it holds counters that change
// on every visit.
func keepRevision(ctx context.Context, tx *sql.Tx, p model.Post) error {
	var subject, text string
	err := tx.QueryRowContext(ctx, "SELECT subject, body_text FROM posts WHERE id = ?", p.ID).Scan(&subject, &text)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	saved, err := postFileURLs(ctx, tx, p.ID)
	if err != nil {
		return err
	}
	var found []string
	for _, f := range p.Files {
		found = append(found, f.URL)
	}
	if subject == p.Subject && text == p.BodyText && slices.Equal(saved, found) {
		return nil
	}

	var id int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO post_revisions (post_id, replaced_at, subject, edited_at, edited_raw, raw_html, body_html, body_text)
		SELECT id, ?, subject, edited_at, edited_raw, raw_html, body_html, body_text FROM posts WHERE id = ?
		RETURNING id`, now(), p.ID).Scan(&id)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO post_revision_files (revision_id, file_id, position)
		SELECT ?, file_id, position FROM post_files WHERE post_id = ?`, id, p.ID)
	return err
}

func postFileURLs(ctx context.Context, tx *sql.Tx, postID int64) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT f.url FROM post_files pf JOIN files f ON f.id = pf.file_id
		WHERE pf.post_id = ? ORDER BY pf.position`, postID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var urls []string
	for rows.Next() {
		var url string
		if err := rows.Scan(&url); err != nil {
			return nil, err
		}
		urls = append(urls, url)
	}
	return urls, rows.Err()
}
