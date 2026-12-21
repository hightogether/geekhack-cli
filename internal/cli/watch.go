package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/hightogether/geekhack-cli/internal/archive"
	"github.com/hightogether/geekhack-cli/internal/forum"
	"github.com/hightogether/geekhack-cli/internal/safetext"
	"github.com/hightogether/geekhack-cli/internal/store"
	"github.com/hightogether/geekhack-cli/internal/watch"
)

type watchReport struct {
	Checked int            `json:"checked"`
	Failed  int            `json:"failed"`
	Topics  []watch.Result `json:"topics"`
}

type watchChange struct {
	TopicID        int64  `json:"topic_id"`
	Title          string `json:"title,omitempty"`
	OPOnly         bool   `json:"op_only,omitempty"`
	AlreadyWatched bool   `json:"already_watched,omitempty"`
	Removed        bool   `json:"removed,omitempty"`
}

func runWatch(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("watch", flag.ContinueOnError)
	dataDir := fs.String("data-dir", "", "")
	opOnly := fs.Bool("op", false, "")
	asJSON := fs.Bool("json", false, "")
	rest, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	action, topicID := "", int64(0)
	if len(rest) > 0 {
		action, rest = rest[0], rest[1:]
	}
	switch action {
	case "", "list":
		if len(rest) != 0 {
			return usageError{"watch " + action + " takes no topic"}
		}
	case "add", "remove":
		if len(rest) != 1 {
			return usageError{"watch " + action + " needs exactly one topic"}
		}
		if topicID, err = parseTopic(rest[0]); err != nil {
			return err
		}
	default:
		return usageError{fmt.Sprintf("unknown watch command %q", action)}
	}
	if *opOnly && action != "add" {
		return usageError{"--op only applies to watch add"}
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
	log := logger(stderr)
	w := &watch.Watcher{
		Store: s,
		Archiver: &archive.Archiver{
			Fetcher: forum.New(forum.Options{UserAgent: userAgent, Log: log}),
			Store:   s,
			Log:     log,
		},
	}

	switch action {
	case "add":
		already, err := w.Add(ctx, topicID, *opOnly)
		if err != nil {
			return err
		}
		topic, err := s.Topic(ctx, topicID)
		if err != nil {
			return err
		}
		change := watchChange{TopicID: topicID, Title: topic.Title, OPOnly: *opOnly, AlreadyWatched: already}
		if *asJSON {
			return writeJSON(stdout, change)
		}
		verb, whose := "Watching", "all new posts"
		if already {
			verb = "Already watching"
		}
		if *opOnly {
			whose = "posts by the thread starter"
		}
		_, err = fmt.Fprintf(stdout, "%s %s (topic %d): %s\n", verb, safetext.Line(topic.Title), topicID, whose)
		return err
	case "remove":
		if err := s.RemoveWatch(ctx, topicID); err != nil {
			return fmt.Errorf("topic %d: %w", topicID, err)
		}
		if *asJSON {
			return writeJSON(stdout, watchChange{TopicID: topicID, Removed: true})
		}
		_, err := fmt.Fprintf(stdout, "Stopped watching topic %d. The archive is kept.\n", topicID)
		return err
	case "list":
		watches, err := s.Watches(ctx)
		if err != nil {
			return err
		}
		if *asJSON {
			return writeJSON(stdout, watches)
		}
		return printWatches(stdout, watches)
	}
	return checkWatches(ctx, w, *asJSON, stdout)
}

func checkWatches(ctx context.Context, w *watch.Watcher, asJSON bool, stdout io.Writer) error {
	results, stopped := w.CheckAll(ctx)
	if results == nil {
		return stopped
	}
	report := watchReport{Checked: len(results), Topics: results}
	for _, r := range results {
		if r.Err != nil {
			report.Failed++
		}
	}
	var err error
	if asJSON {
		err = writeJSON(stdout, report)
	} else {
		err = printReport(stdout, report)
	}
	if err != nil {
		return errors.Join(stopped, err)
	}
	// Only now: what could not be printed is announced again next time. What
	// was printed counts even if the run was interrupted afterwards.
	if err := w.Seen(context.WithoutCancel(ctx), results); err != nil {
		return errors.Join(stopped, err)
	}
	if stopped != nil {
		return stopped
	}
	return watchError(results)
}

// watchError sums up the failed topics. It keeps the kind of the failure, and
// so the exit code, when they all failed the same way.
func watchError(results []watch.Result) error {
	var first error
	failed, mixed := 0, false
	for _, r := range results {
		if r.Err == nil {
			continue
		}
		failed++
		if first == nil {
			first = r.Err
		} else if exitCode(context.Background(), r.Err) != exitCode(context.Background(), first) {
			mixed = true
		}
	}
	if failed == 0 {
		return nil
	}
	summary := fmt.Sprintf("%d of %d topics failed", failed, len(results))
	if mixed {
		return errors.New(summary)
	}
	return fmt.Errorf("%s: %w", summary, first)
}

func printReport(w io.Writer, r watchReport) error {
	if r.Checked == 0 {
		_, err := fmt.Fprintln(w, "No watched topics. Add one with: ghk watch add <url|topic-id>")
		return err
	}
	var b strings.Builder
	withNews := 0
	for _, t := range r.Topics {
		if !t.News() {
			continue
		}
		withNews++
		fmt.Fprintf(&b, "%s (topic %d)\n", safetext.Line(t.Title), t.TopicID)
		if e := t.FirstPostEdited; e != nil {
			fmt.Fprintf(&b, "  FIRST POST EDITED (%s)\n  %s\n", strings.Join(e.Changes, ", "), safetext.Line(e.URL))
		}
		if n := len(t.NewPosts); n > 0 {
			fmt.Fprintf(&b, "  %s\n", plural(n, "new post"))
		}
		for _, p := range t.NewPosts {
			starter := ""
			if p.IsStarter {
				starter = " (starter)"
			}
			fmt.Fprintf(&b, "    %s%s · %s · %s\n    %s\n", safetext.Line(p.Author), starter, p.PostedAt.Format("2006-01-02"), safetext.Line(p.Excerpt), safetext.Line(p.URL))
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "Checked %s: %d with news, %d failed.\n", plural(r.Checked, "topic"), withNews, r.Failed)
	for _, t := range r.Topics {
		if t.Error != "" {
			fmt.Fprintf(&b, "  topic %d: %s\n", t.TopicID, safetext.Line(t.Error))
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func printWatches(w io.Writer, watches []store.Watch) error {
	if len(watches) == 0 {
		_, err := fmt.Fprintln(w, "No watched topics.")
		return err
	}
	var b strings.Builder
	for _, followed := range watches {
		filter := ""
		if followed.OPOnly {
			filter = ", thread starter only"
		}
		fmt.Fprintf(&b, "%d  %s\n  last checked %s%s\n", followed.TopicID, safetext.Line(followed.Title), safetext.Line(followed.LastCheckedAt), filter)
		if followed.LastError != "" {
			fmt.Fprintf(&b, "  last error: %s\n", safetext.Line(followed.LastError))
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func plural(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}
