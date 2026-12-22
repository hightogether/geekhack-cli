package archive

import (
	"context"
	"fmt"

	"github.com/hightogether/geekhack-cli/internal/model"
	"github.com/hightogether/geekhack-cli/internal/parse"
)

// Sync brings the posts of a topic up to date with as few requests as possible,
// without downloading files. It returns the opening post as the forum shows it
// now, and saves it, since that is where creators announce changes.
//
// A complete archive needs no print view: if the first post of the last page
// still has the reply number saved for it, nothing before it is missing, and
// every later post is read. A post deleted between reading two pages can hide
// another one, so only then is the print view read too.
func (a *Archiver) Sync(ctx context.Context, topicID int64) (model.Post, error) {
	opening, err := a.syncPosts(ctx, topicID)
	if err != nil {
		return model.Post{}, err
	}
	var page *parse.Page
	if opening == nil {
		if page, err = a.page(ctx, topicID, 0); err != nil {
			return model.Post{}, err
		}
		opening = &page.Posts[0]
		if opening.ReplyNumber != 0 {
			return model.Post{}, fmt.Errorf("%w: the first page does not start with the opening post", parse.ErrUnexpected)
		}
		if _, _, err := a.Store.SavePage(ctx, page.Topic, page.Posts[:1], true); err != nil {
			return model.Post{}, err
		}
		return *opening, nil
	}
	topic, err := a.Store.Topic(ctx, topicID)
	if err != nil {
		return model.Post{}, err
	}
	_, _, err = a.Store.SavePage(ctx, topic, []model.Post{*opening}, true)
	return *opening, err
}

func (a *Archiver) syncPosts(ctx context.Context, topicID int64) (*model.Post, error) {
	sum := &Summary{}
	complete, err := a.Store.Complete(ctx, topicID)
	if err != nil {
		return nil, err
	}
	if !complete {
		complete, opening, err := a.posts(ctx, topicID, false, sum)
		if err == nil && !complete {
			err = incomplete(sum)
		}
		return opening, err
	}

	from, page, err := a.resume(ctx, topicID)
	if err != nil {
		return nil, err
	}
	if from > 0 {
		first := page.Posts[0]
		saved, known, err := a.Store.ReplyNumber(ctx, topicID, first.ID)
		if err != nil {
			return nil, err
		}
		if !known || saved != first.ReplyNumber {
			a.report().Warn("posts were removed or moved; reading the whole thread again")
			from, page = 0, nil
		}
	}
	w, err := a.walk(ctx, topicID, from, page, false, sum)
	if err != nil {
		return nil, err
	}
	if w.pages > 1 {
		// Until this ends, a later run must not take the archive for complete.
		if err := a.Store.FinishTopic(ctx, topicID, false, w.lastReply+1); err != nil {
			return nil, err
		}
		written, err := a.printView(ctx, topicID)
		if err != nil {
			return nil, err
		}
		sum.PostsOnForum = len(written)
		if sum.missing, err = a.Store.CountMissing(ctx, topicID, written); err != nil {
			return nil, err
		}
		if sum.missing > 0 {
			return nil, incomplete(sum)
		}
	}
	return w.opening, a.Store.FinishTopic(ctx, topicID, true, w.lastReply+1)
}
