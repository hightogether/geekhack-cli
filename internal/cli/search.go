package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/hightogether/geekhack-cli/internal/safetext"
	"github.com/hightogether/geekhack-cli/internal/store"
	"github.com/hightogether/geekhack-cli/internal/ui"
)

func runSearch(ctx context.Context, args []string, stdout, stderr ui.Stream) error {
	fs := flag.NewFlagSet("search", flag.ContinueOnError)
	dataDir := fs.String("data-dir", "", "")
	topic := fs.String("topic", "", "")
	author := fs.String("author", "", "")
	opOnly := fs.Bool("op", false, "")
	limit := fs.Int("limit", 20, "")
	asJSON := fs.Bool("json", false, "")
	words, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(words) == 0 {
		return usageError{"search needs a text to look for"}
	}
	if *limit < 1 {
		return usageError{"--limit must be at least 1"}
	}
	query := store.SearchQuery{Text: strings.Join(words, " "), Author: *author, OPOnly: *opOnly, Limit: *limit + 1}
	if *topic != "" {
		if query.TopicID, err = parseTopic(*topic); err != nil {
			return err
		}
	}
	dir, err := resolveDataDir(*dataDir)
	if err != nil {
		return err
	}

	s, err := store.OpenExisting(ctx, dir)
	if err != nil {
		return err
	}
	defer s.Close()
	if query.TopicID != 0 {
		if _, err := s.Topic(ctx, query.TopicID); err != nil {
			return fmt.Errorf("topic %d: %w", query.TopicID, err)
		}
	}
	hits, err := s.Search(ctx, query)
	if err != nil {
		return err
	}
	more := len(hits) > *limit
	if more {
		hits = hits[:*limit]
	}
	if *asJSON {
		err = writeJSON(stdout, hits)
	} else {
		err = printHits(stdout, stdout.Style, hits)
	}
	if more {
		note := fmt.Sprintf("showing the newest %d; use --limit to see more", *limit)
		fmt.Fprintln(stderr, stderr.Style.Paint(note, ui.Yellow))
	}
	return err
}

func printHits(w io.Writer, st ui.Style, hits []store.Hit) error {
	if len(hits) == 0 {
		_, err := fmt.Fprintln(w, "No matches.")
		return err
	}
	var b strings.Builder
	for i, h := range hits {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "%s\n%s %s\n", st.Paint(safetext.Line(h.TopicTitle), ui.Bold),
			author(st, h.Author, h.IsStarter), st.Paint("· "+h.PostedAt.Format("2006-01-02"), ui.Dim))
		if h.Snippet != "" {
			fmt.Fprintf(&b, "  %s\n", snippet(st, h))
		}
		fmt.Fprintf(&b, "  %s\n", st.Paint(safetext.Line(h.URL), ui.Dim))
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// snippet highlights the matched words. Without color they stay between
// brackets.
func snippet(st ui.Style, h store.Hit) string {
	var b strings.Builder
	for i, part := range h.Parts {
		part = safetext.Line(part)
		switch {
		case i%2 == 0:
			b.WriteString(part)
		case st.Color:
			b.WriteString(st.Paint(part, ui.Bold, ui.Underline))
		default:
			b.WriteString("[" + part + "]")
		}
	}
	return b.String()
}

// author names who wrote a post, and tells the thread starter apart.
func author(st ui.Style, name string, isStarter bool) string {
	if isStarter {
		return st.Paint(safetext.Line(name), ui.Bold, ui.Magenta) + " (starter)"
	}
	return st.Paint(safetext.Line(name), ui.Cyan)
}
