// Package watch follows threads and tells what changed since the last check.
package watch

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/hightogether/geekhack-cli/internal/archive"
	"github.com/hightogether/geekhack-cli/internal/model"
	"github.com/hightogether/geekhack-cli/internal/parse"
	"github.com/hightogether/geekhack-cli/internal/store"
)

const excerptLength = 100

// Watcher checks followed threads.
type Watcher struct {
	Archiver *archive.Archiver
	Store    *store.Store
}

// Post is a new message.
type Post struct {
	PostID    int64     `json:"post_id"`
	Author    string    `json:"author"`
	IsStarter bool      `json:"is_starter"`
	PostedAt  time.Time `json:"posted_at"`
	Excerpt   string    `json:"excerpt"`
	URL       string    `json:"url"`
}

// Edit describes a change of the opening post.
type Edit struct {
	Changes []string `json:"changes"`
	URL     string   `json:"url"`
}

// Result is what one check of a thread found.
type Result struct {
	TopicID         int64  `json:"topic_id"`
	Title           string `json:"title"`
	NewPosts        []Post `json:"new_posts"`
	FirstPostEdited *Edit  `json:"first_post_edited"`
	Error           string `json:"error,omitempty"`
	Err             error  `json:"-"`

	lastSeen int64
	first    store.FirstPost
}

// News reports whether there is something to tell.
func (r Result) News() bool { return len(r.NewPosts) > 0 || r.FirstPostEdited != nil }

// Add starts following a thread. It reads the thread first, so what is already
// there is not announced later. Following a thread again only changes opOnly.
func (w *Watcher) Add(ctx context.Context, topicID int64, opOnly bool) (already bool, err error) {
	err = w.Store.SetWatchOPOnly(ctx, topicID, opOnly)
	if !errors.Is(err, store.ErrNotWatched) {
		return err == nil, err
	}
	opening, err := w.Archiver.Sync(ctx, topicID)
	if err != nil {
		return false, err
	}
	return false, w.Store.AddWatch(ctx, topicID, opOnly, snapshot(opening))
}

// CheckAll checks every followed thread. A thread that fails does not stop the
// others, but a block or an interruption stops everything, and is returned.
// Nothing is marked as seen until Seen is called.
func (w *Watcher) CheckAll(ctx context.Context) ([]Result, error) {
	watches, err := w.Store.Watches(ctx)
	if err != nil {
		return nil, err
	}
	results := []Result{}
	for _, followed := range watches {
		r, err := w.check(ctx, followed)
		if err != nil {
			if ctx.Err() != nil {
				return results, ctx.Err()
			}
			r = Result{TopicID: followed.TopicID, Title: followed.Title, NewPosts: []Post{}, Error: err.Error(), Err: err}
			if err := w.Store.SetWatchError(ctx, followed.TopicID, r.Error); err != nil {
				return results, err
			}
		}
		results = append(results, r)
		if errors.Is(err, parse.ErrBlocked) {
			return results, err
		}
	}
	return results, nil
}

func (w *Watcher) check(ctx context.Context, followed store.Watch) (Result, error) {
	r := Result{TopicID: followed.TopicID, NewPosts: []Post{}, lastSeen: followed.LastSeenPost}
	opening, err := w.Archiver.Sync(ctx, followed.TopicID)
	if err != nil {
		return r, err
	}
	topic, err := w.Store.Topic(ctx, followed.TopicID)
	if err != nil {
		return r, err
	}
	r.Title = topic.Title

	posts, err := w.Store.PostsAfter(ctx, followed.TopicID, followed.LastSeenPost)
	if err != nil {
		return r, err
	}
	for _, p := range posts {
		r.lastSeen = p.ID
		if followed.OPOnly && !p.IsStarter {
			continue
		}
		r.NewPosts = append(r.NewPosts, Post{PostID: p.ID, Author: p.Author, IsStarter: p.IsStarter,
			PostedAt: p.PostedAt, Excerpt: excerpt(p.Text), URL: parse.PostURL(followed.TopicID, p.ID)})
	}

	r.first = snapshot(opening)
	if changes := compare(followed.First, r.first); len(changes) > 0 {
		r.FirstPostEdited = &Edit{Changes: changes, URL: parse.PostURL(followed.TopicID, opening.ID)}
	}
	return r, nil
}

// Seen records that the results were shown, so they are not announced again.
func (w *Watcher) Seen(ctx context.Context, results []Result) error {
	var errs []error
	for _, r := range results {
		if r.Err == nil {
			errs = append(errs, w.Store.MarkSeen(ctx, r.TopicID, r.lastSeen, r.first))
		}
	}
	return errors.Join(errs...)
}

func snapshot(p model.Post) store.FirstPost {
	first := store.FirstPost{ID: p.ID, Subject: p.Subject, Text: p.BodyText, Edited: p.EditedRaw}
	for _, f := range p.Files {
		first.Files = append(first.Files, f.URL)
	}
	return first
}

// compare names what differs between two versions of the opening post. The edit
// date alone is not enough: the forum does not always set it.
func compare(old, now store.FirstPost) []string {
	if old.ID != now.ID {
		return []string{"replaced by another post"}
	}
	var changes []string
	if old.Subject != now.Subject {
		changes = append(changes, "title changed")
	}
	if old.Text != now.Text {
		changes = append(changes, "text changed")
	}
	if !slices.Equal(old.Files, now.Files) {
		changes = append(changes, "images or attachments changed")
	}
	if len(changes) == 0 && old.Edited != now.Edited {
		changes = append(changes, "edited without visible text changes")
	}
	return changes
}

func excerpt(text string) string {
	runes := []rune(strings.Join(strings.Fields(text), " "))
	if len(runes) > excerptLength {
		return string(runes[:excerptLength]) + "…"
	}
	return string(runes)
}
