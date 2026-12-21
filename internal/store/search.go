package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"strings"
	"time"
	"unicode"

	"github.com/hightogether/geekhack-cli/internal/parse"
)

// The index reads its content from posts and follows it through triggers.
// Quoted text stays out of it, so a message is found once.
const schemaSearch = `
CREATE VIRTUAL TABLE posts_fts USING fts5(
	search_subject, search_text,
	content = 'posts', content_rowid = 'id',
	tokenize = 'porter unicode61 remove_diacritics 2'
);
INSERT INTO posts_fts (posts_fts) VALUES ('rebuild');
CREATE TRIGGER posts_fts_insert AFTER INSERT ON posts BEGIN
	INSERT INTO posts_fts (rowid, search_subject, search_text)
	VALUES (new.id, new.search_subject, new.search_text);
END;
CREATE TRIGGER posts_fts_delete AFTER DELETE ON posts BEGIN
	INSERT INTO posts_fts (posts_fts, rowid, search_subject, search_text)
	VALUES ('delete', old.id, old.search_subject, old.search_text);
END;
CREATE TRIGGER posts_fts_update AFTER UPDATE ON posts BEGIN
	INSERT INTO posts_fts (posts_fts, rowid, search_subject, search_text)
	VALUES ('delete', old.id, old.search_subject, old.search_text);
	INSERT INTO posts_fts (rowid, search_subject, search_text)
	VALUES (new.id, new.search_subject, new.search_text);
END;
`

// addSearch fills the search columns from the HTML already saved, then builds
// the index, so nothing has to be downloaded again.
func addSearch(ctx context.Context, tx *sql.Tx) error {
	err := statements(`
		ALTER TABLE posts ADD COLUMN search_subject TEXT NOT NULL DEFAULT '';
		ALTER TABLE posts ADD COLUMN search_text TEXT NOT NULL DEFAULT '';`)(ctx, tx)
	if err != nil {
		return err
	}
	var last int64
	for {
		var id int64
		var reply int
		var subject, body string
		err := tx.QueryRowContext(ctx, "SELECT id, reply_number, subject, body_html FROM posts WHERE id > ? ORDER BY id LIMIT 1", last).
			Scan(&id, &reply, &subject, &body)
		if err == sql.ErrNoRows {
			break
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE posts SET search_subject = ?, search_text = ? WHERE id = ?",
			searchSubject(reply, subject), parse.SearchText(body), id); err != nil {
			return err
		}
		last = id
	}
	return statements(schemaSearch)(ctx, tx)
}

// searchSubject leaves out the automatic "Re: title" of replies, which would
// make every post of a thread match the words of its title.
func searchSubject(replyNumber int, subject string) string {
	if replyNumber > 0 && strings.HasPrefix(subject, "Re: ") {
		return ""
	}
	return subject
}

// SearchQuery selects posts. Zero values do not filter.
type SearchQuery struct {
	Text    string // every word must appear, in any order
	TopicID int64
	Author  string
	OPOnly  bool
	Limit   int
}

// Hit is a post that matched a search.
type Hit struct {
	TopicID    int64     `json:"topic_id"`
	TopicTitle string    `json:"topic_title"`
	PostID     int64     `json:"post_id"`
	Author     string    `json:"author"`
	IsStarter  bool      `json:"is_starter"`
	PostedAt   time.Time `json:"posted_at"`
	Subject    string    `json:"subject"`
	Snippet    string    `json:"snippet"` // matched words are between brackets
	URL        string    `json:"url"`
	// Parts is Snippet cut at the matches, without the brackets: every other
	// part, starting with the second, is a matched word.
	Parts []string `json:"-"`
}

// matchExpression quotes every word, so that no input is read as FTS5 syntax.
// Words made only of symbols are not indexed and are left out.
func matchExpression(text string) string {
	var terms []string
	for _, word := range strings.Fields(text) {
		if strings.IndexFunc(word, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }) < 0 {
			continue
		}
		terms = append(terms, `"`+strings.ReplaceAll(word, `"`, `""`)+`"`)
	}
	return strings.Join(terms, " ")
}

// Search returns matching posts, newest first.
func (s *Store) Search(ctx context.Context, q SearchQuery) ([]Hit, error) {
	hits := []Hit{}
	match := matchExpression(q.Text)
	if match == "" {
		return hits, nil
	}
	query := `
		SELECT p.topic_id, t.title, p.id, p.author, p.is_starter, p.posted_at, p.subject,
			snippet(posts_fts, 1, ?, ?, '…', 24)
		FROM posts_fts
		JOIN posts p ON p.id = posts_fts.rowid
		JOIN topics t ON t.id = p.topic_id
		WHERE posts_fts MATCH ?`
	// Matches are marked with a text no message can hold, so that brackets
	// written by their authors are not taken for them.
	marker := "\x02" + rand.Text() + "\x02"
	args := []any{marker, marker, match}
	if q.TopicID != 0 {
		query += " AND p.topic_id = ?"
		args = append(args, q.TopicID)
	}
	if q.Author != "" {
		query += " AND p.author = ? COLLATE NOCASE"
		args = append(args, q.Author)
	}
	if q.OPOnly {
		query += " AND p.is_starter"
	}
	query += " ORDER BY p.posted_at DESC, p.id DESC LIMIT ?"
	args = append(args, q.Limit)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var h Hit
		var posted string
		if err := rows.Scan(&h.TopicID, &h.TopicTitle, &h.PostID, &h.Author, &h.IsStarter, &posted, &h.Subject, &h.Snippet); err != nil {
			return nil, err
		}
		if h.PostedAt, err = time.Parse(timeLayout, posted); err != nil {
			return nil, err
		}
		h.Parts = strings.Split(strings.Join(strings.Fields(h.Snippet), " "), marker)
		h.Snippet = bracketed(h.Parts)
		h.URL = parse.PostURL(h.TopicID, h.PostID)
		hits = append(hits, h)
	}
	return hits, rows.Err()
}

func bracketed(parts []string) string {
	var b strings.Builder
	for i, part := range parts {
		if i%2 == 1 {
			part = "[" + part + "]"
		}
		b.WriteString(part)
	}
	return b.String()
}
