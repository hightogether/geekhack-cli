package archive

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/hightogether/geekhack-cli/internal/model"
	"github.com/hightogether/geekhack-cli/internal/parse"
	"github.com/hightogether/geekhack-cli/internal/store"
)

// download fetches the files of a topic that are not on disk yet. A file that
// fails is recorded and does not stop the run.
func (a *Archiver) download(ctx context.Context, topicID int64, sum *Summary) error {
	files, err := a.Store.TopicFiles(ctx, topicID)
	if err != nil {
		return err
	}
	// A file can be referenced by several posts.
	seen := map[int64]bool{}
	files = slices.DeleteFunc(files, func(f store.File) bool {
		repeated := seen[f.ID]
		seen[f.ID] = true
		return repeated
	})
	for i, f := range files {
		sum.FilesTotal++
		if f.Status == store.StatusOK && onDisk(a.Store.Dir, f.Path) {
			continue
		}
		if err := a.downloadOne(ctx, topicID, &f, fmt.Sprintf("%d/%d", i+1, len(files))); err != nil {
			// Stop on an interruption or a block; anything else is this file's problem.
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if errors.Is(err, parse.ErrBlocked) {
				return err
			}
			a.report().Fail(fmt.Sprintf("%s: %v", f.URL, err))
			f.Status, f.Error, f.Path = store.StatusFailed, err.Error(), ""
			sum.FilesFailed = append(sum.FilesFailed, Failure{PostID: f.PostID, URL: f.URL, Error: f.Error})
		} else {
			sum.FilesDownloaded++
		}
		if err := a.Store.SaveDownload(ctx, f); err != nil {
			return err
		}
	}
	return nil
}

func onDisk(dir, rel string) bool {
	info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel)))
	return err == nil && info.Mode().IsRegular()
}

func (a *Archiver) downloadOne(ctx context.Context, topicID int64, f *store.File, position string) error {
	folder := path.Join("files", strconv.FormatInt(topicID, 10))
	dir := filepath.Join(a.Store.Dir, filepath.FromSlash(folder))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	short := f.URL
	if f.AttachID != 0 {
		short = "attach=" + strconv.FormatInt(f.AttachID, 10)
	}
	a.report().Progress("downloading "+f.URL, "downloading "+position+"  "+short)

	prefix := strconv.FormatInt(f.AttachID, 10)
	if f.AttachID == 0 {
		hash := sha256.Sum256([]byte(f.URL))
		prefix = hex.EncodeToString(hash[:6])
	}
	temp := filepath.Join(dir, prefix+".download")
	got, err := a.Fetcher.Download(ctx, f.URL, temp, f.Kind == model.KindImage)
	if err != nil {
		return err
	}
	if f.Name == "" {
		f.Name = got.Name
	}
	name := prefix + "-" + safeName(f.Name, got.ContentType)
	if err := os.Rename(temp, filepath.Join(dir, name)); err != nil {
		return fmt.Errorf("saving file: %w", err)
	}
	f.Path, f.SHA256, f.Size, f.ContentType = path.Join(folder, name), got.SHA256, got.Size, got.ContentType
	f.Status, f.Error = store.StatusOK, ""
	return nil
}

var extensions = map[string]string{
	"image/jpeg": ".jpg", "image/png": ".png", "image/gif": ".gif", "image/webp": ".webp",
}

// safeName turns a name chosen by a forum member or a server into one that is
// valid on every system.
func safeName(name, contentType string) string {
	if decoded, err := url.PathUnescape(name); err == nil {
		name = decoded
	}
	name = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, name)
	ext := strings.ToLower(path.Ext(name))
	stem := []rune(strings.TrimSuffix(name, path.Ext(name)))
	if len(stem) > 60 {
		stem = stem[:60]
	}
	if len(ext) < 2 || len(ext) > 8 {
		ext = extensions[contentType]
		if ext == "" {
			if known, _ := mime.ExtensionsByType(contentType); len(known) > 0 {
				ext = known[0]
			}
		}
	}
	if clean := strings.Trim(string(stem), "._"); clean != "" {
		return clean + ext
	}
	return "file" + ext
}
