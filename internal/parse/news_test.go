package parse

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/hightogether/geekhack-cli/internal/model"
)

func TestNewsFeed(t *testing.T) {
	page, err := os.ReadFile("testdata/news_feed.xml")
	if err != nil {
		t.Fatal(err)
	}
	topics, err := NewsFeed(page)
	if err != nil {
		t.Fatal(err)
	}
	want := []model.NewTopic{
		{ID: 903, Title: "[IC] Sample 65% & friends 【v2】", Author: "user_one", AuthorID: 11,
			CreatedAt: time.Date(2026, 12, 21, 14, 46, 57, 0, time.UTC), URL: "https://geekhack.org/index.php?topic=903.0"},
		{ID: 902, Title: "MOVED: Sample keycap set", Author: "José Sample",
			CreatedAt: time.Date(2026, 7, 8, 4, 30, 0, 0, time.UTC), URL: "https://geekhack.org/index.php?topic=902.0", Redirect: true},
	}
	if len(topics) != 2 || topics[0] != want[0] || topics[1] != want[1] {
		t.Errorf("%+v", topics)
	}
}

func TestNewsFeedFailures(t *testing.T) {
	for page, want := range map[string]error{
		`<html><head><title>Just a moment...</title></head><body><br></body></html>`: ErrBlocked,
		`<?xml version="1.0"?><smf:xml-feed xmlns:smf="x"></smf:xml-feed>`:           ErrUnexpected,
		`<?xml version="1.0"?><smf:xml-feed xmlns:smf="x"><article><topic>1</topic>` +
			`<subject>a</subject><poster><name>b</name></poster><time>Today</time></article></smf:xml-feed>`: ErrUnexpected,
		`<html><body>Something else</body></html>`: ErrUnexpected,
	} {
		if _, err := NewsFeed([]byte(page)); !errors.Is(err, want) {
			t.Errorf("%s: %v", page, err)
		}
	}
}
