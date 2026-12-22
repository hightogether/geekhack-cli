package store

import (
	"context"
	"database/sql"
	"errors"
)

// Only the thread IDs of the boards are kept: enough to tell which are new.
const schemaBoards = `
CREATE TABLE boards (
	id              INTEGER PRIMARY KEY,
	last_checked_at TEXT NOT NULL
);
CREATE TABLE board_topics (
	board_id      INTEGER NOT NULL REFERENCES boards(id),
	topic_id      INTEGER NOT NULL,
	first_seen_at TEXT NOT NULL,
	PRIMARY KEY (board_id, topic_id)
) WITHOUT ROWID;
`

// Board returns when a board was last checked and the threads seen in it. The
// time is empty if it never was.
func (s *Store) Board(ctx context.Context, boardID int64) (lastChecked string, seen map[int64]bool, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT last_checked_at FROM boards WHERE id = ?", boardID).Scan(&lastChecked)
	if errors.Is(err, sql.ErrNoRows) {
		return "", map[int64]bool{}, nil
	}
	if err != nil {
		return "", nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT topic_id FROM board_topics WHERE board_id = ?", boardID)
	if err != nil {
		return "", nil, err
	}
	defer rows.Close()
	seen = map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return "", nil, err
		}
		seen[id] = true
	}
	return lastChecked, seen, rows.Err()
}

// MarkBoard records a check of a board and the threads that are now seen.
func (s *Store) MarkBoard(ctx context.Context, boardID int64, topicIDs []int64) error {
	stamp := now()
	return s.tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO boards (id, last_checked_at) VALUES (?, ?)
			ON CONFLICT (id) DO UPDATE SET last_checked_at = excluded.last_checked_at`, boardID, stamp)
		if err != nil {
			return err
		}
		for _, id := range topicIDs {
			_, err := tx.ExecContext(ctx,
				"INSERT OR IGNORE INTO board_topics (board_id, topic_id, first_seen_at) VALUES (?, ?, ?)", boardID, id, stamp)
			if err != nil {
				return err
			}
		}
		return nil
	})
}
