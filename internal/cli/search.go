package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/hightogether/geekhack-cli/internal/safetext"
	"github.com/hightogether/geekhack-cli/internal/store"
)

func runSearch(ctx context.Context, args []string, stdout, stderr io.Writer) error {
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
		err = printHits(stdout, hits)
	}
	if more {
		fmt.Fprintf(stderr, "showing the newest %d; use --limit to see more\n", *limit)
	}
	return err
}

func printHits(w io.Writer, hits []store.Hit) error {
	if len(hits) == 0 {
		_, err := fmt.Fprintln(w, "No matches.")
		return err
	}
	var b strings.Builder
	for i, h := range hits {
		if i > 0 {
			b.WriteString("\n")
		}
		starter := ""
		if h.IsStarter {
			starter = " (starter)"
		}
		fmt.Fprintf(&b, "%s\n%s%s · %s\n", safetext.Line(h.TopicTitle), safetext.Line(h.Author), starter, h.PostedAt.Format("2006-01-02"))
		if h.Snippet != "" {
			fmt.Fprintf(&b, "  %s\n", safetext.Line(h.Snippet))
		}
		fmt.Fprintf(&b, "  %s\n", safetext.Line(h.URL))
	}
	_, err := io.WriteString(w, b.String())
	return err
}
