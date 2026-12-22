package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/hightogether/geekhack-cli/internal/newtopics"
	"github.com/hightogether/geekhack-cli/internal/safetext"
	"github.com/hightogether/geekhack-cli/internal/store"
	"github.com/hightogether/geekhack-cli/internal/ui"
)

type newReport struct {
	Boards []newtopics.Result `json:"boards"`
}

func runNew(ctx context.Context, args []string, stdout, stderr ui.Stream) error {
	fs := flag.NewFlagSet("new", flag.ContinueOnError)
	dataDir := fs.String("data-dir", "", "")
	key := fs.String("board", "", "")
	asJSON := fs.Bool("json", false, "")
	rest, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return usageError{"new takes no arguments"}
	}
	boards := newtopics.Boards
	if *key != "" {
		i := slices.IndexFunc(boards, func(b newtopics.Board) bool { return b.Key == *key })
		if i < 0 {
			return usageError{fmt.Sprintf("unknown board %q; use gb or ic", *key)}
		}
		boards = boards[i : i+1]
	}

	dir, err := resolveDataDir(*dataDir)
	if err != nil {
		return err
	}
	s, err := store.Open(ctx, dir)
	if err != nil {
		return err
	}
	defer s.Close()
	console := &ui.Console{Stream: stderr}
	defer console.Clear()
	c := &newtopics.Checker{Fetcher: newClient(console), Store: s}

	results, stopped := c.Check(ctx, boards)
	console.Clear()
	if len(results) == 0 {
		return stopped
	}
	report := newReport{Boards: results}
	if *asJSON {
		err = writeJSON(stdout, report)
	} else {
		err = printNew(stdout, stdout.Style, report)
	}
	if err != nil {
		return errors.Join(stopped, err)
	}
	// Only now: what could not be printed is announced again next time.
	if err := c.Seen(context.WithoutCancel(ctx), results); err != nil {
		return errors.Join(stopped, err)
	}
	if stopped != nil {
		return stopped
	}
	var failures []error
	for _, r := range results {
		if r.Err != nil {
			failures = append(failures, r.Err)
		}
	}
	return sumFailures(failures, len(results), "boards")
}

func printNew(w io.Writer, st ui.Style, r newReport) error {
	var b strings.Builder
	for i, board := range r.Boards {
		if i > 0 {
			b.WriteString("\n")
		}
		name := st.Paint(board.Name, ui.Bold)
		if board.Error != "" {
			fmt.Fprintf(&b, "%s: %s %s\n", name, st.Paint("FAILED", ui.Red), safetext.Line(board.Error))
			continue
		}
		since := readableTime(board.LastChecked)
		switch n := len(board.Topics); {
		case board.FirstRun:
			fmt.Fprintf(&b, "%s: first check, showing the %d latest threads\n", name, n)
		case n == 0:
			fmt.Fprintf(&b, "%s: no new threads since %s.\n", name, since)
		default:
			fmt.Fprintf(&b, "%s: %s since %s\n", name, st.Paint(plural(n, "new thread"), ui.Bold, ui.Green), since)
		}
		for _, t := range board.Topics {
			moved := ""
			if t.MovedHere {
				moved = " " + st.Paint("(moved here)", ui.Yellow)
			}
			fmt.Fprintf(&b, "  %s\n    %s %s%s\n    %s\n", st.Paint(safetext.Line(t.Title), ui.Bold),
				st.Paint(safetext.Line(t.Author), ui.Cyan), st.Paint("· "+t.CreatedAt.Format("2006-01-02"), ui.Dim),
				moved, st.Paint(safetext.Line(t.URL), ui.Dim))
		}
		if board.MayHaveMissed {
			fmt.Fprintf(&b, "%s more threads were created since %s than the forum lists, so some were not shown:\n  %s\n",
				st.Paint("WARNING:", ui.Bold, ui.Yellow), since, st.Paint(board.URL, ui.Dim))
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}
