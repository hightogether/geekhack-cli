package export

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/hightogether/geekhack-cli/internal/model"
	"github.com/hightogether/geekhack-cli/internal/store"
)

func TestExport(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	url := "https://img.test/a.png"
	post := model.Post{ID: 2, TopicID: 1, Author: "someone", Subject: "Hi", BodyHTML: `<img class="bbc_img" src="` + url + `">`,
		Files: []model.FileRef{{URL: url, Kind: model.KindImage}}}
	if _, _, err := s.SavePage(ctx, model.Topic{ID: 1, Title: "A thread", BoardID: 70}, []model.Post{post}, false); err != nil {
		t.Fatal(err)
	}
	files, err := s.TopicFiles(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	f := files[0]
	f.Status, f.Path, f.ContentType = store.StatusOK, "files/1/a.png", "image/png"
	if err := s.SaveDownload(ctx, f); err != nil {
		t.Fatal(err)
	}

	for format, want := range map[string]string{Markdown: "![](../files/1/a.png)", JSON: `"path": "../files/1/a.png"`} {
		path := DefaultPath(s.Dir, 1, format)
		if err := ToFile(ctx, s, 1, format, path); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(got), want) {
			t.Errorf("%s: %v\n%s", format, err, got)
		}
	}

	if _, err := store.Open(ctx, s.Dir); err != store.ErrBusy {
		t.Errorf("second open = %v", err)
	}
}
