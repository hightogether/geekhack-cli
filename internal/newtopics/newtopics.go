// Package newtopics tells which threads were created in a board since the last
// check. It only reads the board's list of new threads.
package newtopics

import (
	"context"
	"errors"
	"math"

	"github.com/hightogether/geekhack-cli/internal/model"
	"github.com/hightogether/geekhack-cli/internal/parse"
	"github.com/hightogether/geekhack-cli/internal/store"
)

const (
	listLimit  = 50  // threads asked for, enough for weeks
	maxLimit   = 255 // the most the forum gives, asked for after a long absence
	firstShown = 5   // threads shown the first time
)

// Board is a subforum that can be checked.
type Board struct {
	Key  string // as given to --board
	ID   int64
	Name string
}

// Boards are the ones ghk knows about.
var Boards = []Board{
	{Key: "gb", ID: 70, Name: "Group Buys"},
	{Key: "ic", ID: 132, Name: "Interest Checks"},
}

// Fetcher gets forum pages.
type Fetcher interface {
	Page(ctx context.Context, url string) ([]byte, error)
}

// Checker looks for new threads.
type Checker struct {
	Fetcher Fetcher
	Store   *store.Store
}

// Result is what one check of a board found.
type Result struct {
	Board         string           `json:"board"`
	BoardID       int64            `json:"board_id"`
	Name          string           `json:"name"`
	URL           string           `json:"url"`
	FirstRun      bool             `json:"first_run"`
	LastChecked   string           `json:"last_checked_at,omitempty"`
	MayHaveMissed bool             `json:"may_have_missed"`
	Topics        []model.NewTopic `json:"topics"` // newest first
	Error         string           `json:"error,omitempty"`
	Err           error            `json:"-"`

	listed []int64 // every thread read, to mark as seen
}

// Check looks at each board. A board that fails does not stop the others, but a
// block or an interruption stops everything, and is returned. Nothing is marked
// as seen until Seen is called.
func (c *Checker) Check(ctx context.Context, boards []Board) ([]Result, error) {
	results := []Result{}
	for _, board := range boards {
		r, err := c.check(ctx, board)
		if err != nil {
			if ctx.Err() != nil {
				return results, ctx.Err()
			}
			r = newResult(board)
			r.Error, r.Err = err.Error(), err
		}
		results = append(results, r)
		if errors.Is(err, parse.ErrBlocked) {
			return results, err
		}
	}
	return results, nil
}

func newResult(b Board) Result {
	return Result{Board: b.Key, BoardID: b.ID, Name: b.Name, URL: parse.BoardURL(b.ID), Topics: []model.NewTopic{}}
}

func (c *Checker) check(ctx context.Context, board Board) (Result, error) {
	r := newResult(board)
	lastChecked, seen, err := c.Store.Board(ctx, board.ID)
	if err != nil {
		return r, err
	}
	r.LastChecked, r.FirstRun = lastChecked, lastChecked == ""

	oldestSeen, newestSeen := int64(math.MaxInt64), int64(0)
	for id := range seen {
		oldestSeen, newestSeen = min(oldestSeen, id), max(newestSeen, id)
	}

	topics, err := c.list(ctx, board, listLimit)
	if err != nil {
		return r, err
	}
	if !r.FirstRun && gap(topics, listLimit, newestSeen) {
		if topics, err = c.list(ctx, board, maxLimit); err != nil {
			return r, err
		}
		r.MayHaveMissed = gap(topics, maxLimit, newestSeen)
	}

	for _, t := range topics {
		r.listed = append(r.listed, t.ID)
		switch {
		case t.Redirect || seen[t.ID]:
		case r.FirstRun:
			if len(r.Topics) < firstShown {
				r.Topics = append(r.Topics, t)
			}
		// Threads older than every seen one only come into view when newer ones
		// are deleted.
		case t.ID > oldestSeen:
			t.MovedHere = t.ID < newestSeen
			r.Topics = append(r.Topics, t)
		}
	}
	return r, nil
}

func (c *Checker) list(ctx context.Context, board Board, limit int) ([]model.NewTopic, error) {
	page, err := c.Fetcher.Page(ctx, parse.NewTopicsURL(board.ID, limit))
	if err != nil {
		return nil, err
	}
	return parse.NewsFeed(page)
}

// gap reports whether threads may lie between the list and the newest seen one:
// the list is full and all of it is newer. Thread IDs grow with creation.
func gap(topics []model.NewTopic, limit int, newestSeen int64) bool {
	if len(topics) < limit {
		return false // the whole board
	}
	for _, t := range topics {
		if t.ID <= newestSeen {
			return false
		}
	}
	return true
}

// Seen records that the results were shown, so they are not announced again.
func (c *Checker) Seen(ctx context.Context, results []Result) error {
	var errs []error
	for _, r := range results {
		if r.Err == nil {
			errs = append(errs, c.Store.MarkBoard(ctx, r.BoardID, r.listed))
		}
	}
	return errors.Join(errs...)
}
