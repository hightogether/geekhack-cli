// Package model holds the data types shared by the parser, the store and the exporters.
package model

import "time"

// Kinds of downloadable files referenced by a post.
const (
	KindAttachment = "attachment"
	KindImage      = "image"
)

// Topic describes a forum thread.
type Topic struct {
	ID          int64  `json:"id"`
	BoardID     int64  `json:"board_id"`
	BoardName   string `json:"board_name"`
	Title       string `json:"title"`
	StarterID   int64  `json:"starter_id,omitempty"`
	StarterName string `json:"starter_name,omitempty"`
}

// Post is a single message of a thread.
type Post struct {
	ID          int64      `json:"id"`
	TopicID     int64      `json:"topic_id"`
	ReplyNumber int        `json:"reply_number"`        // 0 is the opening post
	AuthorID    int64      `json:"author_id,omitempty"` // 0 for guests and deleted accounts
	Author      string     `json:"author"`
	IsStarter   bool       `json:"is_starter"`
	Subject     string     `json:"subject"`
	PostedAt    time.Time  `json:"posted_at"`
	PostedAtRaw string     `json:"posted_at_raw"`
	EditedAt    *time.Time `json:"edited_at,omitempty"`
	EditedRaw   string     `json:"edited_raw,omitempty"`
	RawHTML     string     `json:"-"` // the whole post block, kept for reprocessing
	BodyHTML    string     `json:"body_html"`
	BodyText    string     `json:"body_text"`
	Files       []FileRef  `json:"-"`
}

// FileRef is an image or attachment found in a post.
type FileRef struct {
	URL      string
	Kind     string
	AttachID int64  // 0 for external images
	Name     string // empty when the page does not give one
}

// NewTopic is a thread as the list of new threads of a board gives it.
type NewTopic struct {
	ID        int64     `json:"topic_id"`
	Title     string    `json:"title"`
	Author    string    `json:"author"`
	AuthorID  int64     `json:"author_id,omitempty"` // 0 for guests and deleted accounts
	CreatedAt time.Time `json:"created_at"`
	URL       string    `json:"url"`
	MovedHere bool      `json:"moved_here,omitempty"` // older than threads already seen
	Redirect  bool      `json:"-"`                    // the notice of a thread moved away
}
