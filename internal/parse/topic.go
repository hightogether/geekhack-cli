// Package parse turns forum pages into model values. It never touches the network.
package parse

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // Windows has no system time zone database

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/net/html/charset"

	"github.com/hightogether/geekhack-cli/internal/model"
)

var (
	// ErrNotAccessible means the thread does not exist or guests cannot see it.
	ErrNotAccessible = errors.New("topic is missing or not visible without logging in")
	// ErrBlocked means the forum answered with a CAPTCHA or anti-bot page.
	ErrBlocked = errors.New("the forum returned a CAPTCHA or anti-bot page")
	// ErrUnexpected means the page does not have the structure the parser knows.
	ErrUnexpected = errors.New("unexpected page structure")
)

// Page is one page of a thread.
type Page struct {
	Topic      model.Topic
	Posts      []model.Post
	NextOffset int // 0 when this is the last page
}

const dateLayout = "Mon, 02 January 2006, 15:04:05"

var (
	datePattern    = `\w{3}, \d{2} \w+ \d{4}, \d{2}:\d{2}:\d{2}`
	postedPattern  = regexp.MustCompile(`(?:Reply #(\d+) )?on:\s*(` + datePattern + `)`)
	editedPattern  = regexp.MustCompile(`Last Edit:\s*(` + datePattern + `)`)
	messageIDRegex = regexp.MustCompile(`^msg_(\d+)$`)
)

// forumZone is the zone the forum shows to guests (US Central).
var forumZone = func() *time.Location {
	loc, err := time.LoadLocation("America/Chicago")
	if err != nil {
		panic(err) // the database is embedded
	}
	return loc
}()

func parseDate(raw string) (time.Time, error) {
	t, err := time.ParseInLocation(dateLayout, raw, forumZone)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: date %q", ErrUnexpected, raw)
	}
	return t.UTC(), nil
}

// document decodes the forum's ISO-8859-1 pages and strips session IDs.
func document(r io.Reader) (*goquery.Document, error) {
	decoded, err := charset.NewReaderLabel("iso-8859-1", r)
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(decoded)
	if err != nil {
		return nil, err
	}
	return goquery.NewDocumentFromReader(strings.NewReader(StripSession(string(raw))))
}

// classify explains a page that has no posts.
func classify(doc *goquery.Document) error {
	title := strings.TrimSpace(doc.Find("title").First().Text())
	if strings.Contains(doc.Text(), "missing or off limits to you") {
		return ErrNotAccessible
	}
	if isChallenge(doc) {
		return ErrBlocked
	}
	return fmt.Errorf("%w: no posts found (page title %q)", ErrUnexpected, title)
}

func isChallenge(doc *goquery.Document) bool {
	return strings.TrimSpace(doc.Find("title").First().Text()) == "Just a moment..." ||
		doc.Find(".g-recaptcha, .h-captcha, #challenge-form, .cf-turnstile").Length() > 0
}

// IsChallenge reports whether a page is a CAPTCHA or an anti-bot page.
func IsChallenge(page io.Reader) bool {
	doc, err := document(page)
	return err == nil && isChallenge(doc)
}

// TopicPage parses one page of a thread.
func TopicPage(r io.Reader, topicID int64) (*Page, error) {
	doc, err := document(r)
	if err != nil {
		return nil, err
	}
	wrappers := doc.Find("#quickModForm div.post_wrapper")
	if wrappers.Length() == 0 {
		return nil, classify(doc)
	}

	page := &Page{Topic: model.Topic{ID: topicID}}
	crumbs := doc.Find(".navigate_section").First()
	page.Topic.Title = strings.TrimSpace(crumbs.Find("li.last a span").First().Text())
	board := crumbs.Find(`a[href*="board="]`).Last()
	page.Topic.BoardName = strings.TrimSpace(board.Text())
	href, _ := board.Attr("href")
	page.Topic.BoardID = firstNumber(boardParam, href)
	if page.Topic.Title == "" || page.Topic.BoardID == 0 {
		return nil, fmt.Errorf("%w: missing thread title or board", ErrUnexpected)
	}
	last, _ := crumbs.Find("li.last a").First().Attr("href")
	if got := firstNumber(topicParam, last); got != topicID {
		return nil, fmt.Errorf("%w: asked for topic %d, got %d", ErrUnexpected, topicID, got)
	}

	for i := range wrappers.Length() {
		post, err := parsePost(wrappers.Eq(i), topicID)
		if err != nil {
			return nil, err
		}
		if post.IsStarter && page.Topic.StarterName == "" {
			page.Topic.StarterID, page.Topic.StarterName = post.AuthorID, post.Author
		}
		page.Posts = append(page.Posts, post)
	}
	for i := 1; i < len(page.Posts); i++ {
		if page.Posts[i].ReplyNumber != page.Posts[i-1].ReplyNumber+1 {
			return nil, fmt.Errorf("%w: reply #%d follows #%d, some posts were not recognised",
				ErrUnexpected, page.Posts[i].ReplyNumber, page.Posts[i-1].ReplyNumber)
		}
	}
	page.NextOffset = nextOffset(doc, topicID, page.Posts[0].ReplyNumber)
	return page, nil
}

// nextOffset returns the smallest page offset after current, or 0.
func nextOffset(doc *goquery.Document, topicID int64, current int) int {
	var offsets []int
	doc.Find(".pagelinks a.navPages").Each(func(_ int, a *goquery.Selection) {
		href, _ := a.Attr("href")
		m := topicParam.FindStringSubmatch(href)
		if m == nil || m[1] != strconv.FormatInt(topicID, 10) {
			return
		}
		if offset, err := strconv.Atoi(m[2]); err == nil && offset > current {
			offsets = append(offsets, offset)
		}
	})
	if len(offsets) == 0 {
		return 0
	}
	sort.Ints(offsets)
	return offsets[0]
}

func parsePost(w *goquery.Selection, topicID int64) (model.Post, error) {
	post := model.Post{TopicID: topicID}
	body := w.Find(".postarea > .post > div.inner").First()
	id, _ := body.Attr("id")
	m := messageIDRegex.FindStringSubmatch(id)
	if m == nil {
		return post, fmt.Errorf("%w: post without a message ID", ErrUnexpected)
	}
	post.ID, _ = strconv.ParseInt(m[1], 10, 64)
	fail := func(what string) (model.Post, error) {
		return post, fmt.Errorf("%w: post %d has no %s", ErrUnexpected, post.ID, what)
	}

	heading := w.Find(".poster > h4").First()
	if profile := heading.Find(`a[href*="action=profile"]`).First(); profile.Length() > 0 {
		href, _ := profile.Attr("href")
		post.AuthorID = firstNumber(userParam, href)
		post.Author = strings.TrimSpace(profile.Text())
	} else {
		post.Author = strings.TrimSpace(heading.Text())
	}
	if post.Author == "" {
		return fail("author")
	}
	post.IsStarter = w.Find(".poster li.threadstarter").Length() > 0
	post.Subject = strings.TrimSpace(w.Find(".keyinfo h5 a").First().Text())
	if post.Subject == "" {
		return fail("subject")
	}

	stamp := postedPattern.FindStringSubmatch(w.Find(".keyinfo > .smalltext").First().Text())
	if stamp == nil {
		return fail("readable date")
	}
	post.ReplyNumber, _ = strconv.Atoi(stamp[1]) // empty for the opening post
	post.PostedAtRaw = stamp[2]
	var err error
	if post.PostedAt, err = parseDate(stamp[2]); err != nil {
		return post, err
	}
	if edit := editedPattern.FindStringSubmatch(w.Find(".moderatorbar > .modified").Text()); edit != nil {
		edited, err := parseDate(edit[1])
		if err != nil {
			return post, err
		}
		post.EditedAt, post.EditedRaw = &edited, edit[1]
	}

	if post.RawHTML, err = goquery.OuterHtml(w); err != nil {
		return post, err
	}
	if post.BodyHTML, err = body.Html(); err != nil {
		return post, err
	}
	post.BodyText = Text(post.BodyHTML)
	footer := w.Find(".postarea > div.attachments").First()
	post.Files = files(body, footer, topicID)
	return post, nil
}

// files collects the images and attachments of a post, without duplicates.
func files(body, footer *goquery.Selection, topicID int64) []model.FileRef {
	var refs []model.FileRef
	index := map[string]int{}
	add := func(ref model.FileRef) {
		if i, seen := index[ref.URL]; seen {
			if refs[i].Name == "" {
				refs[i].Name = ref.Name
			}
			return
		}
		index[ref.URL] = len(refs)
		refs = append(refs, ref)
	}
	// Quotes can embed attachments of other threads; keep the topic of the link.
	attachment := func(id int64, href, name string) {
		owner := firstNumber(topicParam, href)
		if owner == 0 {
			owner = topicID
		}
		add(model.FileRef{URL: AttachmentURL(owner, id), Kind: model.KindAttachment, AttachID: id, Name: name})
	}

	body.Find(`a[href*="action=dlattach"], img`).Each(func(_ int, s *goquery.Selection) {
		if goquery.NodeName(s) == "a" {
			// Only links that wrap a thumbnail embed the file in this post;
			// plain links usually point at other threads.
			href, _ := s.Attr("href")
			if id := attachID(href); id != 0 && s.Find("img").Length() > 0 {
				attachment(id, href, "")
			}
			return
		}
		if s.HasClass("smiley") || s.Closest(`a[href*="action=dlattach"]`).Length() > 0 {
			return
		}
		src, _ := s.Attr("src")
		if id := attachID(src); id != 0 {
			attachment(id, src, "")
		} else if s.HasClass("bbc_img") {
			if u := absoluteURL(src); u != "" {
				add(model.FileRef{URL: u, Kind: model.KindImage})
			}
		}
	})
	footer.Find(`a[href*="action=dlattach"]`).Each(func(_ int, a *goquery.Selection) {
		href, _ := a.Attr("href")
		if id := attachID(href); id != 0 {
			attachment(id, href, strings.TrimSpace(a.Text()))
		}
	})
	return refs
}

// PrintPostDates returns when each post of a thread was written, as its print
// view lists them.
func PrintPostDates(r io.Reader) ([]time.Time, error) {
	doc, err := document(r)
	if err != nil {
		return nil, err
	}
	headers := doc.Find("#posts > dt.postheader")
	if headers.Length() == 0 {
		return nil, classify(doc)
	}
	dates := make([]time.Time, headers.Length())
	for i := range dates {
		// The title and the author come before, also in bold.
		raw := strings.TrimSpace(headers.Eq(i).Find("strong").Last().Text())
		if dates[i], err = parseDate(raw); err != nil {
			return nil, err
		}
	}
	return dates, nil
}
