package parse

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// BaseURL is the forum entry point every relative link resolves against.
const BaseURL = "https://geekhack.org/index.php"

var (
	sessionParam = regexp.MustCompile(`PHPSESSID=[0-9A-Za-z,-]+(&amp;|&|;)?`)
	attachParam  = regexp.MustCompile(`[?&;]attach=(\d+)`)
	topicParam   = regexp.MustCompile(`[?&;]topic=(\d+)(?:\.(\d+))?`)
	boardParam   = regexp.MustCompile(`[?&;]board=(\d+)`)
	userParam    = regexp.MustCompile(`[?&;]u=(\d+)`)
)

// StripSession removes the session identifier SMF adds to links.
func StripSession(page string) string {
	return sessionParam.ReplaceAllString(page, "")
}

func firstNumber(re *regexp.Regexp, s string) int64 {
	m := re.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	n, _ := strconv.ParseInt(m[1], 10, 64)
	return n
}

// attachID returns the attachment ID of a download link, or 0 if href is not one.
func attachID(href string) int64 {
	u, err := url.Parse(href)
	if err != nil || !isForumHost(u.Hostname()) || !strings.Contains(u.RawQuery, "action=dlattach") {
		return 0
	}
	return firstNumber(attachParam, href)
}

func isForumHost(host string) bool {
	return host == "" || host == "geekhack.org" || host == "www.geekhack.org"
}

// AttachmentURL builds the canonical download link of an attachment.
func AttachmentURL(topicID, id int64) string {
	return BaseURL + "?action=dlattach;topic=" + strconv.FormatInt(topicID, 10) + ".0;attach=" + strconv.FormatInt(id, 10)
}

// absoluteURL resolves a link found in a page. It returns "" for anything that
// is not a web or mail address.
func absoluteURL(href string) string {
	base, err := url.Parse(BaseURL)
	if err != nil {
		return ""
	}
	u, err := base.Parse(strings.TrimSpace(href))
	if err != nil {
		return ""
	}
	switch u.Scheme {
	case "http", "https", "mailto":
		return u.String()
	}
	return ""
}

// PostURL builds the address that opens a thread at one post.
func PostURL(topicID, postID int64) string {
	id := strconv.FormatInt(postID, 10)
	return BaseURL + "?topic=" + strconv.FormatInt(topicID, 10) + ".msg" + id + "#msg" + id
}

// TopicURL builds the address of a thread.
func TopicURL(topicID int64) string {
	return BaseURL + "?topic=" + strconv.FormatInt(topicID, 10) + ".0"
}

// NewTopicsURL builds the address of the feed with the newest threads of a board.
func NewTopicsURL(boardID int64, limit int) string {
	return BaseURL + "?action=.xml;sa=news;type=smf;board=" + strconv.FormatInt(boardID, 10) + ";limit=" + strconv.Itoa(limit)
}

// BoardURL builds the address of a board listed by creation date.
func BoardURL(boardID int64) string {
	return BaseURL + "?board=" + strconv.FormatInt(boardID, 10) + ".0;sort=first_post;desc"
}
