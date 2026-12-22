package store

import (
	"context"
	"database/sql"
)

type migration func(context.Context, *sql.Tx) error

// migrations are applied in order, each in its own transaction; PRAGMA
// user_version records how many ran.
var migrations = []migration{
	statements(schemaArchive),
	addSearch,
	statements(schemaWatches),
	statements(schemaBoards),
	statements(schemaRevisions),
}

func statements(query string) migration {
	return func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, query)
		return err
	}
}

const schemaArchive = `
CREATE TABLE topics (
	id              INTEGER PRIMARY KEY,
	board_id        INTEGER NOT NULL,
	board_name      TEXT NOT NULL,
	title           TEXT NOT NULL,
	starter_id      INTEGER NOT NULL DEFAULT 0,
	starter_name    TEXT NOT NULL DEFAULT '',
	first_seen_at   TEXT NOT NULL,
	last_run_at     TEXT NOT NULL,
	complete        INTEGER NOT NULL DEFAULT 0,
	posts_on_forum  INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE posts (
	id            INTEGER PRIMARY KEY,
	topic_id      INTEGER NOT NULL REFERENCES topics(id),
	reply_number  INTEGER NOT NULL,
	author_id     INTEGER NOT NULL,
	author        TEXT NOT NULL,
	is_starter    INTEGER NOT NULL,
	subject       TEXT NOT NULL,
	posted_at     TEXT NOT NULL,
	posted_at_raw TEXT NOT NULL,
	edited_at     TEXT,
	edited_raw    TEXT NOT NULL DEFAULT '',
	raw_html      TEXT NOT NULL,
	body_html     TEXT NOT NULL,
	body_text     TEXT NOT NULL
);
CREATE INDEX posts_by_topic ON posts(topic_id, posted_at, id);
CREATE TABLE files (
	id           INTEGER PRIMARY KEY,
	url          TEXT NOT NULL UNIQUE,
	kind         TEXT NOT NULL,
	attach_id    INTEGER NOT NULL DEFAULT 0,
	name         TEXT NOT NULL DEFAULT '',
	local_path   TEXT NOT NULL DEFAULT '',
	sha256       TEXT NOT NULL DEFAULT '',
	size         INTEGER NOT NULL DEFAULT 0,
	content_type TEXT NOT NULL DEFAULT '',
	status       TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'ok', 'failed')),
	error        TEXT NOT NULL DEFAULT '',
	fetched_at   TEXT
);
CREATE TABLE post_files (
	post_id  INTEGER NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
	file_id  INTEGER NOT NULL REFERENCES files(id),
	position INTEGER NOT NULL,
	PRIMARY KEY (post_id, file_id)
);
`
