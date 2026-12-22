package parse

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"html"
	"strconv"
	"strings"

	"golang.org/x/net/html/charset"

	"github.com/hightogether/geekhack-cli/internal/model"
)

// movedPrefix starts the subject of the notice SMF leaves in a board when a
// thread is moved out of it.
const movedPrefix = "MOVED: "

type newsFeed struct {
	XMLName  xml.Name `xml:"xml-feed"`
	Articles []struct {
		Time    string `xml:"time"`
		Topic   string `xml:"topic"`
		Subject string `xml:"subject"`
		Poster  struct {
			Name string `xml:"name"`
			ID   string `xml:"id"`
		} `xml:"poster"`
	} `xml:"article"`
}

// NewsFeed parses the feed of the newest threads of a board
// (action=.xml;sa=news;type=smf), newest first.
func NewsFeed(page []byte) ([]model.NewTopic, error) {
	var feed newsFeed
	decoder := xml.NewDecoder(bytes.NewReader(page))
	decoder.CharsetReader = charset.NewReaderLabel
	if err := decoder.Decode(&feed); err != nil {
		// Not the feed: find out whether it is a block or a login page.
		doc, docErr := document(bytes.NewReader(page))
		if docErr != nil {
			return nil, docErr
		}
		return nil, classify(doc)
	}
	// The boards read are never empty: nothing means they could not be seen.
	if len(feed.Articles) == 0 {
		return nil, fmt.Errorf("%w: the list of new threads is empty", ErrUnexpected)
	}

	topics := make([]model.NewTopic, 0, len(feed.Articles))
	for _, a := range feed.Articles {
		id, err := strconv.ParseInt(strings.TrimSpace(a.Topic), 10, 64)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("%w: thread without an ID", ErrUnexpected)
		}
		// The forum sends both as HTML.
		title := strings.TrimSpace(html.UnescapeString(a.Subject))
		author := strings.TrimSpace(html.UnescapeString(a.Poster.Name))
		if title == "" || author == "" {
			return nil, fmt.Errorf("%w: thread %d has no title or author", ErrUnexpected, id)
		}
		created, err := parseDate(strings.TrimSpace(a.Time))
		if err != nil {
			return nil, err
		}
		authorID, _ := strconv.ParseInt(strings.TrimSpace(a.Poster.ID), 10, 64) // 0 for guests
		topics = append(topics, model.NewTopic{
			ID: id, Title: title, Author: author, AuthorID: authorID, CreatedAt: created,
			URL: TopicURL(id), Redirect: strings.HasPrefix(title, movedPrefix),
		})
	}
	return topics, nil
}
