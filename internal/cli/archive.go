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

func runArchive(ctx context.Context, args []string, stdout, stderr io.Writer) error {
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
	log := logger(stderr)
	a := &archive.Archiver{
		Fetcher: forum.New(forum.Options{UserAgent: userAgent, Log: log}),
		Store:   s,
		Log:     log,
	}

	sum, runErr := a.Run(ctx, topicID, *refresh)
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
		err = printResult(stdout, result)
	}
	return errors.Join(runErr, err)
}

func printResult(w io.Writer, r archiveResult) error {
	var b strings.Builder
	fmt.Fprintf(&b, "%s (topic %d)\n", safetext.Line(r.Topic.Title), r.Topic.ID)
	fmt.Fprintf(&b, "Posts:   %d archived, %d on the forum, %d new, %d updated\n", r.PostsArchived, r.PostsOnForum, r.PostsAdded, r.PostsUpdated)
	fmt.Fprintf(&b, "Files:   %d total, %d downloaded now, %d failed\n", r.FilesTotal, r.FilesDownloaded, len(r.FilesFailed))
	fmt.Fprintf(&b, "Saved:   %s\n", safetext.Line(r.DataDir))
	if r.Export != "" {
		fmt.Fprintf(&b, "Export:  %s\n", safetext.Line(r.Export))
	}
	if len(r.FilesFailed) > 0 {
		b.WriteString("Failed files:\n")
		for _, f := range r.FilesFailed {
			fmt.Fprintf(&b, "  post %d: %s (%s)\n", f.PostID, safetext.Line(f.URL), safetext.Line(f.Error))
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// logger prints one line per message of the work in progress.
func logger(w io.Writer) func(string, ...any) {
	return func(format string, args ...any) {
		fmt.Fprintln(w, safetext.Line(fmt.Sprintf(format, args...)))
	}
}
