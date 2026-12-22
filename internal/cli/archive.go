package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/hightogether/geekhack-cli/internal/archive"
	"github.com/hightogether/geekhack-cli/internal/export"
	"github.com/hightogether/geekhack-cli/internal/forum"
	"github.com/hightogether/geekhack-cli/internal/safetext"
	"github.com/hightogether/geekhack-cli/internal/store"
	"github.com/hightogether/geekhack-cli/internal/ui"
)

type archiveResult struct {
	*archive.Summary
	DataDir string `json:"data_dir"`
	Export  string `json:"export,omitempty"`
}

var topicQuery = regexp.MustCompile(`(?:^|[;&])topic=(\d+)(?:[.;&]|$)`)

// parseTopic accepts a topic ID or a thread address.
func parseTopic(arg string) (int64, error) {
	bad := usageError{fmt.Sprintf("%q is not a Geekhack topic ID or thread address", arg)}
	text := arg
	if _, err := strconv.ParseInt(arg, 10, 64); err != nil {
		if !strings.Contains(arg, "://") {
			arg = "https://" + arg
		}
		u, err := url.Parse(arg)
		if err != nil || (u.Hostname() != "geekhack.org" && u.Hostname() != "www.geekhack.org") {
			return 0, bad
		}
		m := topicQuery.FindStringSubmatch(u.RawQuery)
		if m == nil {
			return 0, bad
		}
		text = m[1]
	}
	id, err := strconv.ParseInt(text, 10, 64)
	if err != nil || id <= 0 {
		return 0, bad
	}
	return id, nil
}

func runArchive(ctx context.Context, args []string, stdout, stderr ui.Stream) error {
	fs := flag.NewFlagSet("archive", flag.ContinueOnError)
	dataDir := fs.String("data-dir", "", "")
	format := fs.String("format", "", "")
	output := fs.String("output", "", "")
	refresh := fs.Bool("refresh", false, "")
	asJSON := fs.Bool("json", false, "")
	rest, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(rest) != 1 {
		return usageError{"archive needs exactly one topic"}
	}
	topicID, err := parseTopic(rest[0])
	if err != nil {
		return err
	}
	switch *format {
	case "", export.JSON, export.Markdown:
	default:
		return usageError{fmt.Sprintf("unknown format %q", *format)}
	}
	if *output != "" && *format == "" {
		return usageError{"--output needs --format"}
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
	a := newArchiver(s, console)

	sum, runErr := a.Run(ctx, topicID, *refresh)
	console.Clear()
	if sum == nil {
		return runErr
	}
	result := archiveResult{Summary: sum, DataDir: s.Dir}
	if *format != "" {
		result.Export = *output
		if result.Export == "" {
			result.Export = export.DefaultPath(s.Dir, topicID, *format)
		}
		if err := export.ToFile(ctx, s, topicID, *format, result.Export); err != nil {
			return errors.Join(runErr, fmt.Errorf("export: %w", err))
		}
	}
	if *asJSON {
		err = writeJSON(stdout, result)
	} else {
		err = printResult(stdout, stdout.Style, result)
	}
	return errors.Join(runErr, err)
}

func printResult(w io.Writer, st ui.Style, r archiveResult) error {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s\n", st.Paint(safetext.Line(r.Topic.Title), ui.Bold), st.Paint(fmt.Sprintf("(topic %d)", r.Topic.ID), ui.Dim))
	added := fmt.Sprintf("%d new", r.PostsAdded)
	if r.PostsAdded > 0 {
		added = st.Paint(added, ui.Green)
	}
	failed := fmt.Sprintf("%d failed", len(r.FilesFailed))
	if len(r.FilesFailed) > 0 {
		failed = st.Paint(failed, ui.Red)
	}
	fmt.Fprintf(&b, "Posts:   %d archived, %d on the forum, %s, %d updated\n", r.PostsArchived, r.PostsOnForum, added, r.PostsUpdated)
	fmt.Fprintf(&b, "Files:   %d total, %d downloaded now, %s\n", r.FilesTotal, r.FilesDownloaded, failed)
	fmt.Fprintf(&b, "Saved:   %s\n", st.Paint(safetext.Line(r.DataDir), ui.Dim))
	if r.Export != "" {
		fmt.Fprintf(&b, "Export:  %s\n", st.Paint(safetext.Line(r.Export), ui.Dim))
	}
	if len(r.FilesFailed) > 0 {
		fmt.Fprintln(&b, st.Paint("Failed files:", ui.Red))
		for _, f := range r.FilesFailed {
			fmt.Fprintf(&b, "  post %d: %s (%s)\n", f.PostID, st.Paint(safetext.Line(f.URL), ui.Dim), safetext.Line(f.Error))
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// newArchiver builds an archiver that tells console how it is going.
func newArchiver(s *store.Store, console *ui.Console) *archive.Archiver {
	return &archive.Archiver{Fetcher: newClient(console), Store: s, Reporter: console}
}

// newClient builds a forum client that reports its retries to console.
func newClient(console *ui.Console) *forum.Client {
	retrying := func(format string, args ...any) { console.Warn(fmt.Sprintf(format, args...)) }
	return forum.New(forum.Options{UserAgent: userAgent(), Log: retrying})
}
