package watch

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hightogether/geekhack-cli/internal/archive"
	"github.com/hightogether/geekhack-cli/internal/forum"
	"github.com/hightogether/geekhack-cli/internal/parse"
	"github.com/hightogether/geekhack-cli/internal/store"
)

const pageSize = 2

type message struct {
	id      int
	starter bool
	body    string
	edited  string
}

// date is when the message with an ID was written.
func date(id int) string {
	return time.Date(2021, 8, 7, 2, 0, id, 0, time.UTC).Format("Mon, 02 January 2006, 15:04:05")
}

// fakeForum serves threads of anonymous messages, without any network.
type fakeForum struct {
	threads  map[int][]message
	fail     map[int]error
	requests []string
}

func (f *fakeForum) Page(_ context.Context, url string) ([]byte, error) {
	f.requests = append(f.requests, url)
	var topic, offset int
	print := strings.Contains(url, "printpage")
	if _, err := fmt.Sscanf(url[strings.Index(url, "topic="):], "topic=%d.%d", &topic, &offset); err != nil {
		return nil, err
	}
	if err := f.fail[topic]; err != nil {
		return nil, err
	}
	posts := f.threads[topic]
	if print {
		var b strings.Builder
		b.WriteString(`<dl id="posts">`)
		for _, m := range posts {
			fmt.Fprintf(&b, `<dt class="postheader">Post by: <strong>member</strong> on <strong>%s</strong></dt>`, date(m.id))
		}
		b.WriteString(`</dl>`)
		return []byte(b.String()), nil
	}
	// Like SMF: round down to a page and never go past the last one.
	offset = min(offset, len(posts)-1)
	offset -= offset % pageSize

	var b strings.Builder
	fmt.Fprintf(&b, `<div class="navigate_section"><ul><li><a href="index.php?board=70.0">GB</a></li>`+
		`<li class="last"><a href="index.php?topic=%d.0"><span>Thread %d</span></a></li></ul></div><div class="pagelinks">`, topic, topic)
	for i := 0; i < len(posts); i += pageSize {
		fmt.Fprintf(&b, `<a class="navPages" href="index.php?topic=%d.%d">x</a>`, topic, i)
	}
	b.WriteString(`</div><form id="quickModForm">`)
	for i := offset; i < min(offset+pageSize, len(posts)); i++ {
		m, reply, author, badge, edited := posts[i], "", "member", "", ""
		if i > 0 {
			reply = fmt.Sprintf("Reply #%d ", i)
		}
		if m.starter {
			author, badge = "maker", `<ul><li class="threadstarter">Thread Starter</li></ul>`
		}
		if m.edited != "" {
			edited = "Last Edit: " + m.edited
		}
		fmt.Fprintf(&b, `<div class="post_wrapper"><div class="poster"><h4>%s</h4>%s</div><div class="postarea">`+
			`<div class="keyinfo"><h5><a>Subject</a></h5><div class="smalltext">%son: %s</div></div>`+
			`<div class="post"><div class="inner" id="msg_%d">%s</div></div>`+
			`</div><div class="moderatorbar"><div class="modified">%s</div></div></div>`, author, badge, reply, date(m.id), m.id, m.body, edited)
	}
	b.WriteString(`</form>`)
	return []byte(b.String()), nil
}

func (f *fakeForum) Download(context.Context, string, string, bool) (forum.File, error) {
	return forum.File{}, errors.New("watch must not download files")
}

func thread(ids ...int) []message {
	var posts []message
	for i, id := range ids {
		posts = append(posts, message{id: id, starter: i == 0, body: fmt.Sprintf("message %d", id)})
	}
	return posts
}

func setup(t *testing.T, f *fakeForum) *Watcher {
	t.Helper()
	s, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return &Watcher{Archiver: &archive.Archiver{Fetcher: f, Store: s}, Store: s}
}

func add(t *testing.T, w *Watcher, topic int64, opOnly bool) {
	t.Helper()
	if _, err := w.Add(context.Background(), topic, opOnly); err != nil {
		t.Fatal(err)
	}
}

// check runs one watch and marks it as seen.
func check(t *testing.T, w *Watcher) []Result {
	t.Helper()
	results, err := w.CheckAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Seen(context.Background(), results); err != nil {
		t.Fatal(err)
	}
	return results
}

func ids(r Result) []int64 {
	got := []int64{}
	for _, p := range r.NewPosts {
		got = append(got, p.PostID)
	}
	return got
}

func TestNewPosts(t *testing.T) {
	f := &fakeForum{threads: map[int][]message{7: thread(1, 2, 3, 4, 5)}}
	w := setup(t, f)
	add(t, w, 7, false)

	f.requests = nil
	if r := check(t, w)[0]; r.News() || r.Err != nil {
		t.Fatalf("first check: %+v", r)
	}
	if len(f.requests) != 2 { // the last page and the first one
		t.Errorf("quiet thread: %v", f.requests)
	}

	f.threads[7] = append(f.threads[7], thread(9, 6, 7, 8)[1:]...)
	// An archive run in between must not hide the new posts.
	if _, err := w.Archiver.Run(context.Background(), 7, false); err != nil && !strings.Contains(err.Error(), "watch must") {
		t.Fatal(err)
	}
	r := check(t, w)[0]
	if !slices.Equal(ids(r), []int64{6, 7, 8}) || r.NewPosts[0].Excerpt != "message 6" {
		t.Fatalf("new posts: %+v", r)
	}
	if r := check(t, w)[0]; r.News() {
		t.Fatalf("announced twice: %+v", r)
	}
}

func TestNotSeenUntilShown(t *testing.T) {
	f := &fakeForum{threads: map[int][]message{7: thread(1, 2)}}
	w := setup(t, f)
	add(t, w, 7, false)
	f.threads[7] = thread(1, 2, 3)
	if _, err := w.CheckAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r := check(t, w)[0]; !slices.Equal(ids(r), []int64{3}) {
		t.Fatalf("%+v", r)
	}
}

func TestOnlyThreadStarter(t *testing.T) {
	f := &fakeForum{threads: map[int][]message{7: thread(1, 2)}}
	w := setup(t, f)
	add(t, w, 7, true)
	f.threads[7] = append(f.threads[7], message{id: 3, body: "question"}, message{id: 4, starter: true, body: "answer"}, message{id: 5})
	if r := check(t, w)[0]; !slices.Equal(ids(r), []int64{4}) {
		t.Fatalf("%+v", r)
	}
	// Posts that were filtered out are not announced after changing the filter.
	if already, err := w.Add(context.Background(), 7, false); err != nil || !already {
		t.Fatal(already, err)
	}
	if r := check(t, w)[0]; r.News() {
		t.Fatalf("%+v", r)
	}
}

func TestDeletedPosts(t *testing.T) {
	f := &fakeForum{threads: map[int][]message{7: thread(1, 2, 3, 4, 5, 6, 7)}}
	w := setup(t, f)
	add(t, w, 7, false)

	f.threads[7] = thread(1, 5, 6, 7, 8, 9) // three removed, two added
	if r := check(t, w)[0]; !slices.Equal(ids(r), []int64{8, 9}) {
		t.Fatalf("%+v", r)
	}
	f.requests = nil
	check(t, w)
	if len(f.requests) != 2 {
		t.Errorf("the whole thread is read only once: %v", f.requests)
	}
}

func TestFirstPostEdited(t *testing.T) {
	for name, posts := range map[string][]int{"one page": {1, 2}, "several pages": {1, 2, 3, 4, 5}} {
		f := &fakeForum{threads: map[int][]message{7: thread(posts...)}}
		w := setup(t, f)
		add(t, w, 7, true)

		f.threads[7][0].body = "delayed until May"
		f.threads[7][0].edited = "Mon, 09 August 2021, 10:00:00"
		r := check(t, w)[0]
		if r.FirstPostEdited == nil || !slices.Equal(r.FirstPostEdited.Changes, []string{"text changed"}) {
			t.Fatalf("%s: %+v", name, r.FirstPostEdited)
		}
		if r := check(t, w)[0]; r.News() {
			t.Fatalf("%s: announced twice: %+v", name, r.FirstPostEdited)
		}
		// Changed without an edit date, as within the forum's grace period.
		f.threads[7][0].body = "delayed until June"
		if r := check(t, w)[0]; r.FirstPostEdited == nil {
			t.Fatalf("%s: silent edit missed", name)
		}
	}
}

func TestFailures(t *testing.T) {
	f := &fakeForum{threads: map[int][]message{7: thread(1), 8: thread(2)}, fail: map[int]error{}}
	w := setup(t, f)
	add(t, w, 7, false)
	add(t, w, 8, false)

	f.fail[7] = forum.ErrNetwork
	f.threads[8] = thread(2, 3)
	results := check(t, w)
	if len(results) != 2 || !errors.Is(results[0].Err, forum.ErrNetwork) || !slices.Equal(ids(results[1]), []int64{3}) {
		t.Fatalf("%+v", results)
	}

	f.fail[7], f.requests = parse.ErrBlocked, nil
	results, err := w.CheckAll(context.Background())
	if !errors.Is(err, parse.ErrBlocked) || len(results) != 1 || len(f.requests) != 1 {
		t.Fatalf("a block must stop everything: %v %+v %v", err, results, f.requests)
	}

	if _, err := w.Add(context.Background(), 9, false); err == nil {
		t.Error("added a thread that does not exist")
	}
}

// A moderator merges a thread into another when both are archived.
func TestMergedThreads(t *testing.T) {
	ctx := context.Background()
	f := &fakeForum{threads: map[int][]message{7: thread(1, 2, 5), 8: thread(3, 4)}}
	w := setup(t, f)
	add(t, w, 7, false)
	if _, err := w.Archiver.Run(ctx, 8, false); err != nil {
		t.Fatal(err)
	}

	f.threads = map[int][]message{7: thread(1, 2, 3, 4, 5, 6)}
	if r := check(t, w)[0]; r.Err != nil || !slices.Equal(ids(r), []int64{6}) {
		t.Fatalf("%+v", r)
	}
	sum, err := w.Archiver.Run(ctx, 7, false)
	if err != nil || sum.PostsArchived != 6 {
		t.Fatalf("%+v, %v", sum, err)
	}
	if n, err := w.Store.CountPosts(ctx, 8); err != nil || n != 0 {
		t.Errorf("%d posts left in the old thread, %v", n, err)
	}
}
