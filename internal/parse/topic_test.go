package parse

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hightogether/geekhack-cli/internal/model"
)

const fixtureTopic = 114105

func fixture(t *testing.T, name string) *bytes.Reader {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.NewReader(b)
}

func parseFixture(t *testing.T, name string) *Page {
	t.Helper()
	page, err := TopicPage(fixture(t, name), fixtureTopic)
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func TestTopicPage(t *testing.T) {
	page := parseFixture(t, "topic_page.html")
	want := model.Topic{ID: fixtureTopic, BoardID: 70, BoardName: "Group Buys and Preorders", Title: "[GB] Example Keyboard", StarterID: 100, StarterName: "user1"}
	if page.Topic != want {
		t.Errorf("topic = %+v", page.Topic)
	}
	if page.NextOffset != 50 || len(page.Posts) != 3 {
		t.Fatalf("next offset %d, %d posts", page.NextOffset, len(page.Posts))
	}
	first := page.Posts[0]
	if first.ID != 3073179 || first.ReplyNumber != 0 || !first.IsStarter || first.Author != "user1" {
		t.Errorf("first post = %+v", first)
	}
	// Guests see US Central time, which is UTC-5 in August.
	if got := first.PostedAt.Format(time.RFC3339); got != "2021-08-07T07:19:44Z" {
		t.Errorf("posted at %s", got)
	}
	if first.EditedAt == nil || first.EditedRaw != "Thu, 04 June 2026, 23:42:55" {
		t.Errorf("edited = %v %q", first.EditedAt, first.EditedRaw)
	}
	if strings.Contains(first.RawHTML+first.BodyHTML, "PHPSESSID") || first.RawHTML == "" {
		t.Error("raw HTML is empty or keeps the session ID")
	}
	for i, p := range page.Posts {
		if p.ReplyNumber != i {
			t.Errorf("post %d has reply number %d", i, p.ReplyNumber)
		}
	}
}

func TestAttachmentBlock(t *testing.T) {
	page := parseFixture(t, "topic_attachments.html")
	files := page.Posts[0].Files
	if page.NextOffset != 0 || len(files) != 2 {
		t.Fatalf("next %d, files %+v", page.NextOffset, files)
	}
	want := model.FileRef{URL: AttachmentURL(fixtureTopic, 291334), Kind: model.KindAttachment, AttachID: 291334, Name: "drawing.jpg"}
	if files[0] != want {
		t.Errorf("file = %+v", files[0])
	}
}

func TestQuote(t *testing.T) {
	post := parseFixture(t, "topic_quote.html").Posts[0]
	if post.IsStarter || !strings.Contains(post.BodyText, "> Lorem ipsum.") {
		t.Errorf("text = %q", post.BodyText)
	}
}

func TestErrors(t *testing.T) {
	cases := map[string]struct {
		page string
		want error
	}{
		"login wall":    {readString(t, "not_accessible.html"), ErrNotAccessible},
		"captcha":       {`<html><head><title>Just a moment...</title></head></html>`, ErrBlocked},
		"unknown":       {`<html><head><title>Hi</title></head></html>`, ErrUnexpected},
		"changed date":  {strings.Replace(readString(t, "topic_quote.html"), "Thu, 02 September 2021", "Today", 1), ErrUnexpected},
		"missing id":    {strings.Replace(readString(t, "topic_quote.html"), `id="msg_3079480">`, `>`, 1), ErrUnexpected},
		"skipped posts": {strings.Replace(readString(t, "topic_page.html"), "Reply #1 on", "Reply #7 on", 1), ErrUnexpected},
	}
	for name, c := range cases {
		if _, err := TopicPage(strings.NewReader(c.page), fixtureTopic); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", name, err, c.want)
		}
	}
}

func readString(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestPrintPostDates(t *testing.T) {
	dates, err := PrintPostDates(fixture(t, "print_page.html"))
	posts := parseFixture(t, "topic_page.html").Posts // the same ones
	if err != nil || len(dates) != len(posts) {
		t.Fatalf("%v, %v", dates, err)
	}
	for i, p := range posts {
		if !dates[i].Equal(p.PostedAt) {
			t.Errorf("post %d: %s in the print view, %s in the thread", i, dates[i], p.PostedAt)
		}
	}
	changed := strings.Replace(readString(t, "print_page.html"), "Fri, 13 August 2021", "Today", 1)
	if _, err := PrintPostDates(strings.NewReader(changed)); !errors.Is(err, ErrUnexpected) {
		t.Errorf("unreadable date: %v", err)
	}
}

func TestMarkdown(t *testing.T) {
	body := `Hi <strong>there</strong><br /><img src="https://x.test/a.png" class="bbc_img" />` +
		`<a href="javascript:alert(1)">bad</a> &lt;script&gt;<div class="oharaEmbed youtube" id="oh_abc"></div>`
	got := Markdown(body, func(u string) string { return strings.Replace(u, "https://x.test/", "files/", 1) })
	want := "Hi **there**\n![](files/a.png)bad &lt;script>\n[https://youtu.be/abc](https://youtu.be/abc)"
	if got != want {
		t.Errorf("got %q", got)
	}
}

func TestInlineAttachmentLinks(t *testing.T) {
	body := `<a href="index.php?action=dlattach;topic=9.0;attach=5">` +
		`<img src="https://cdn.geekhack.org/Themes/Nostalgia/images/icons/clip.gif" />a.zip</a>`
	want := "[a.zip](" + AttachmentURL(9, 5) + ")"
	if got := Markdown(body, nil); got != want {
		t.Errorf("markdown = %q, want %q", got, want)
	}
	page := strings.Replace(readString(t, "topic_quote.html"), `<div class="inner" id="msg_3079480">`, `<div class="inner" id="msg_3079480">`+body, 1)
	got, err := TopicPage(strings.NewReader(page), fixtureTopic)
	if err != nil {
		t.Fatal(err)
	}
	if files := got.Posts[0].Files; len(files) != 1 || files[0].URL != AttachmentURL(9, 5) {
		t.Errorf("files = %+v", files)
	}
}
