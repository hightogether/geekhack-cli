// Package archive downloads a thread into the store, resuming where it left off.
package archive

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/hightogether/geekhack-cli/internal/forum"
	"github.com/hightogether/geekhack-cli/internal/model"
	"github.com/hightogether/geekhack-cli/internal/parse"
	"github.com/hightogether/geekhack-cli/internal/store"
)

// ErrIncomplete means fewer posts were saved than the forum reports.
var ErrIncomplete = errors.New("the archive has fewer posts than the forum")

// Fetcher is the part of forum.Client the archiver needs.
type Fetcher interface {
	Page(ctx context.Context, url string) ([]byte, error)
	Download(ctx context.Context, url, dest string, wantImage bool) (forum.File, error)
}

// Archiver archives threads.
type Archiver struct {
	Fetcher Fetcher
	Store   *store.Store
	Log     func(format string, args ...any)
}

// Failure is a file that could not be downloaded.
type Failure struct {
	PostID int64  `json:"post_id"`
	URL    string `json:"url"`
	Error  string `json:"error"`
}

// Summary describes the result of a run.
type Summary struct {
	Topic           model.Topic `json:"topic"`
	PostsOnForum    int         `json:"posts_on_forum"`
	PostsArchived   int         `json:"posts_archived"`
	PostsAdded      int         `json:"posts_added"`
	PostsUpdated    int         `json:"posts_updated"`
	FilesTotal      int         `json:"files_total"`
	FilesDownloaded int         `json:"files_downloaded"`
	FilesFailed     []Failure   `json:"files_failed"`
}

// Run archives a topic. With refresh, every page is read again and saved posts
// are updated. The summary is meaningful even when the error is ErrIncomplete.
func (a *Archiver) Run(ctx context.Context, topicID int64, refresh bool) (*Summary, error) {
	sum := &Summary{FilesFailed: []Failure{}}
	complete, _, err := a.posts(ctx, topicID, refresh, sum)
	if err != nil {
		return nil, err
	}
	if err := a.download(ctx, topicID, sum); err != nil {
		return nil, err
	}
	if sum.Topic, err = a.Store.Topic(ctx, topicID); err != nil {
		return nil, err
	}
	if !complete {
		return sum, incomplete(sum)
	}
	return sum, nil
}

func incomplete(sum *Summary) error {
	return fmt.Errorf("%w (%d of %d); run the command again", ErrIncomplete, sum.PostsArchived, sum.PostsOnForum)
}

// posts saves what is missing of a thread and checks the count against the
// print view. It returns the opening post if its page was read.
func (a *Archiver) posts(ctx context.Context, topicID int64, refresh bool, sum *Summary) (bool, *model.Post, error) {
	from, fetched := 0, (*parse.Page)(nil)
	if !refresh {
		var err error
		if from, fetched, err = a.resume(ctx, topicID); err != nil {
			return false, nil, err
		}
	}
	walked, err := a.walk(ctx, topicID, from, fetched, refresh, sum)
	if err != nil {
		return false, nil, err
	}

	data, err := a.Fetcher.Page(ctx, parse.BaseURL+"?action=printpage;topic="+strconv.FormatInt(topicID, 10)+".0")
	if err != nil {
		return false, nil, err
	}
	if sum.PostsOnForum, err = parse.PrintPostCount(bytes.NewReader(data)); err != nil {
		return false, nil, fmt.Errorf("print view: %w", err)
	}
	if sum.PostsArchived, err = a.Store.CountPosts(ctx, topicID); err != nil {
		return false, nil, err
	}
	if sum.PostsArchived < sum.PostsOnForum && from > 0 {
		a.log("some posts are missing; reading the whole thread again")
		if walked, err = a.walk(ctx, topicID, 0, nil, false, sum); err != nil {
			return false, nil, err
		}
		if sum.PostsArchived, err = a.Store.CountPosts(ctx, topicID); err != nil {
			return false, nil, err
		}
	}
	complete := sum.PostsArchived >= sum.PostsOnForum
	if err := a.Store.FinishTopic(ctx, topicID, complete, sum.PostsOnForum); err != nil {
		return false, nil, err
	}
	return complete, walked.opening, nil
}

func (a *Archiver) log(format string, args ...any) {
	if a.Log != nil {
		a.Log(format, args...)
	}
}

func (a *Archiver) page(ctx context.Context, topicID int64, offset int) (*parse.Page, error) {
	a.log("reading topic %d from post %d", topicID, offset+1)
	data, err := a.Fetcher.Page(ctx, fmt.Sprintf("%s?topic=%d.%d", parse.BaseURL, topicID, offset))
	if err != nil {
		return nil, err
	}
	page, err := parse.TopicPage(bytes.NewReader(data), topicID)
	if err != nil {
		return nil, fmt.Errorf("topic %d, offset %d: %w", topicID, offset, err)
	}
	return page, nil
}

// resume finds where to continue reading, and returns that page. Deleted posts
// move later ones to earlier pages, so it steps back until a page starts with a
// known post.
func (a *Archiver) resume(ctx context.Context, topicID int64) (int, *parse.Page, error) {
	offset, err := a.Store.LastReplyNumber(ctx, topicID)
	if err != nil || offset == 0 {
		return 0, nil, err
	}
	for {
		page, err := a.page(ctx, topicID, offset)
		if err != nil {
			return 0, nil, err
		}
		first := page.Posts[0]
		known, err := a.Store.HasPost(ctx, first.ID)
		if err != nil {
			return 0, nil, err
		}
		if known || first.ReplyNumber == 0 {
			return offset, page, nil
		}
		offset = first.ReplyNumber - 1
	}
}

// walked is what reading to the end of a thread found.
type walked struct {
	opening   *model.Post // nil unless the first page was read
	lastReply int
}

// walk saves every page from offset to the end, one transaction per page. page
// is the one at offset, if already read.
func (a *Archiver) walk(ctx context.Context, topicID int64, offset int, page *parse.Page, refresh bool, sum *Summary) (walked, error) {
	var w walked
	for {
		if page == nil {
			var err error
			if page, err = a.page(ctx, topicID, offset); err != nil {
				return w, err
			}
		}
		added, updated, err := a.Store.SavePage(ctx, page.Topic, page.Posts, refresh)
		if err != nil {
			return w, err
		}
		sum.PostsAdded += added
		sum.PostsUpdated += updated
		if first := page.Posts[0]; first.ReplyNumber == 0 {
			w.opening = &first
		}
		w.lastReply = page.Posts[len(page.Posts)-1].ReplyNumber
		if page.NextOffset == 0 {
			return w, nil
		}
		offset, page = page.NextOffset, nil
	}
}
