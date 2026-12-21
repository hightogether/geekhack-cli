// Package export writes an archived thread as JSON or Markdown.
package export

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/hightogether/geekhack-cli/internal/model"
	"github.com/hightogether/geekhack-cli/internal/parse"
	"github.com/hightogether/geekhack-cli/internal/store"
)

// Supported formats.
const (
	JSON     = "json"
	Markdown = "markdown"
)

// DefaultPath is where an export goes when no output file is given.
func DefaultPath(dataDir string, topicID int64, format string) string {
	ext := "md"
	if format == JSON {
		ext = "json"
	}
	return filepath.Join(dataDir, "exports", fmt.Sprintf("topic-%d.%s", topicID, ext))
}

type post struct {
	model.Post
	Files []store.File `json:"files"`
}

type thread struct {
	Topic model.Topic `json:"topic"`
	Posts []post      `json:"posts"`
}

// ToFile writes the export of a topic to path. File paths in the output are
// relative to the folder of path.
func ToFile(ctx context.Context, s *store.Store, topicID int64, format, path string) error {
	t, err := load(ctx, s, topicID)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := relativePaths(t, s.Dir, filepath.Dir(path)); err != nil {
		return err
	}
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	defer out.Close()
	switch format {
	case JSON:
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		err = enc.Encode(t)
	case Markdown:
		err = writeMarkdown(out, t)
	default:
		err = fmt.Errorf("unknown format %q", format)
	}
	if err != nil {
		return err
	}
	return out.Close()
}

func load(ctx context.Context, s *store.Store, topicID int64) (*thread, error) {
	topic, err := s.Topic(ctx, topicID)
	if err != nil {
		return nil, err
	}
	posts, err := s.Posts(ctx, topicID)
	if err != nil {
		return nil, err
	}
	files, err := s.TopicFiles(ctx, topicID)
	if err != nil {
		return nil, err
	}
	byPost := map[int64][]store.File{}
	for _, f := range files {
		byPost[f.PostID] = append(byPost[f.PostID], f)
	}
	t := &thread{Topic: topic, Posts: make([]post, len(posts))}
	for i, p := range posts {
		t.Posts[i] = post{Post: p, Files: byPost[p.ID]}
		if t.Posts[i].Files == nil {
			t.Posts[i].Files = []store.File{}
		}
	}
	return t, nil
}

func relativePaths(t *thread, dataDir, outDir string) error {
	base, err := filepath.Abs(outDir)
	if err != nil {
		return err
	}
	for _, p := range t.Posts {
		for i, f := range p.Files {
			if f.Path == "" {
				continue
			}
			abs, err := filepath.Abs(filepath.Join(dataDir, filepath.FromSlash(f.Path)))
			if err != nil {
				return err
			}
			if rel, err := filepath.Rel(base, abs); err == nil {
				abs = rel
			} // else: another Windows drive, keep the full path
			p.Files[i].Path = filepath.ToSlash(abs)
		}
	}
	return nil
}

var oneLine = strings.NewReplacer("\n", " ", "#", `\#`, "[", `\[`, "]", `\]`, "<", "&lt;", "*", `\*`, "_", `\_`)

func writeMarkdown(w io.Writer, t *thread) error {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n%s · %s?topic=%d.0\n", oneLine.Replace(t.Topic.Title), oneLine.Replace(t.Topic.BoardName), parse.BaseURL, t.Topic.ID)
	for _, p := range t.Posts {
		starter := ""
		if p.IsStarter {
			starter = " (thread starter)"
		}
		fmt.Fprintf(&b, "\n---\n\n## %s%s · %s\n\nPost %d · %s\n\n", oneLine.Replace(p.Author), starter,
			p.PostedAt.Format("2006-01-02 15:04 UTC"), p.ID, oneLine.Replace(p.Subject))

		local := map[string]string{}
		for _, f := range p.Files {
			if f.Path != "" {
				local[f.URL] = f.Path
			}
		}
		shown := map[string]bool{}
		body := parse.Markdown(p.BodyHTML, func(url string) string {
			if path, ok := local[url]; ok {
				shown[url] = true
				return path
			}
			return url
		})
		b.WriteString(body + "\n")

		// Files the text does not show, such as the attachment list.
		var extra []string
		for _, f := range p.Files {
			if shown[f.URL] || f.Path == "" {
				continue
			}
			name := f.Name
			if name == "" {
				name = filepath.Base(f.Path)
			}
			mark := ""
			if strings.HasPrefix(f.ContentType, "image/") {
				mark = "!"
			}
			extra = append(extra, fmt.Sprintf("- %s[%s](<%s>)", mark, oneLine.Replace(name), f.Path))
		}
		if len(extra) > 0 {
			b.WriteString("\nAttachments:\n\n" + strings.Join(extra, "\n") + "\n")
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}
