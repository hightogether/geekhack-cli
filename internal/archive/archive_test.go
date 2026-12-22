package archive

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hightogether/geekhack-cli/internal/forum"
	"github.com/hightogether/geekhack-cli/internal/store"
)

const (
	topic    = 7
	pageSize = 2
)

// fakeForum serves a thread made of the given post IDs, without any network.
type fakeForum struct {
	posts    []int
	requests []string
	broken   string // URL substring whose download fails
	stopAt   string // URL substring whose page fails
	onPage   func(url string)
}

// date is when the post with an ID was written.
func date(id int) string {
	return time.Date(2021, 8, 7, 2, 0, id, 0, time.UTC).Format("Mon, 02 January 2006, 15:04:05")
}

func (f *fakeForum) Page(_ context.Context, url string) ([]byte, error) {
	f.requests = append(f.requests, url)
	if f.onPage != nil {
		defer f.onPage(url)
	}
	if f.stopAt != "" && strings.Contains(url, f.stopAt) {
		return nil, forum.ErrNetwork
	}
	if strings.Contains(url, "printpage") {
		var b strings.Builder
		b.WriteString(`<dl id="posts">`)
		for _, id := range f.posts {
			fmt.Fprintf(&b, `<dt class="postheader">Post by: <strong>someone</strong> on <strong>%s</strong></dt>`, date(id))
		}
		b.WriteString(`</dl>`)
		return []byte(b.String()), nil
	}
	var offset int
	if _, err := fmt.Sscanf(url[strings.Index(url, "topic="):], "topic=7.%d", &offset); err != nil {
		return nil, err
	}
	// Like SMF: round down to a page and never go past the last one.
	offset = min(offset, len(f.posts)-1)
	offset -= offset % pageSize

	var b strings.Builder
	b.WriteString(`<div class="navigate_section"><ul><li><a href="index.php?board=70.0">GB</a></li>` +
		`<li class="last"><a href="index.php?topic=7.0"><span>Title</span></a></li></ul></div><div class="pagelinks">`)
	for i := 0; i < len(f.posts); i += pageSize {
		fmt.Fprintf(&b, `<a class="navPages" href="index.php?topic=7.%d">x</a>`, i)
	}
	b.WriteString(`</div><form id="quickModForm">`)
	for i := offset; i < min(offset+pageSize, len(f.posts)); i++ {
		reply := ""
		if i > 0 {
			reply = fmt.Sprintf("Reply #%d ", i)
		}
		fmt.Fprintf(&b, `<div class="post_wrapper"><div class="poster"><h4>someone</h4></div><div class="postarea">`+
			`<div class="keyinfo"><h5><a>Subject</a></h5><div class="smalltext">%son: %s</div></div>`+
			`<div class="post"><div class="inner" id="msg_%d"><img class="bbc_img" src="https://img.test/%d.png"></div></div>`+
			`</div></div>`, reply, date(f.posts[i]), f.posts[i], f.posts[i])
	}
	b.WriteString(`</form>`)
	return []byte(b.String()), nil
}

func (f *fakeForum) Download(_ context.Context, url, dest string, _ bool) (forum.File, error) {
	f.requests = append(f.requests, url)
	if f.broken != "" && strings.Contains(url, f.broken) {
		return forum.File{}, errors.New("HTTP 404")
	}
	return forum.File{ContentType: "image/png", Size: 1, Name: "p.png"}, os.WriteFile(dest, []byte("x"), 0o600)
}

func (f *fakeForum) count(substr string) (n int) {
	for _, r := range f.requests {
		if strings.Contains(r, substr) {
			n++
		}
	}
	return n
}

func setup(t *testing.T, f *fakeForum) *Archiver {
	t.Helper()
	s, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "data dir"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return &Archiver{Fetcher: f, Store: s}
}

func run(t *testing.T, a *Archiver) *Summary {
	t.Helper()
	sum, err := a.Run(context.Background(), topic, false)
	if err != nil {
		t.Fatal(err)
	}
	return sum
}

func TestRepeatAddsOnlyWhatIsNew(t *testing.T) {
	f := &fakeForum{posts: []int{1, 2, 3, 4, 5}, broken: "/3.png"}
	a := setup(t, f)
	sum := run(t, a)
	if sum.PostsAdded != 5 || sum.PostsArchived != 5 || sum.FilesDownloaded != 4 || len(sum.FilesFailed) != 1 {
		t.Fatalf("first run: %+v", sum)
	}

	f.requests, f.broken = nil, ""
	sum = run(t, a)
	if sum.PostsAdded != 0 || sum.PostsArchived != 5 || sum.FilesDownloaded != 1 || len(f.requests) != 3 {
		t.Fatalf("second run: %+v %v", sum, f.requests)
	}

	f.posts = append(f.posts, 6, 7)
	if sum = run(t, a); sum.PostsAdded != 2 || sum.PostsArchived != 7 {
		t.Fatalf("new posts: %+v", sum)
	}
}

func TestDeletedPosts(t *testing.T) {
	f := &fakeForum{posts: []int{1, 2, 3, 4, 5, 6, 7}}
	a := setup(t, f)
	run(t, a)
	f.posts = []int{1, 5, 6, 7, 8, 9} // 2, 3 and 4 removed, two added
	sum := run(t, a)
	if sum.PostsAdded != 2 || sum.PostsArchived != 9 || sum.PostsOnForum != 6 {
		t.Fatalf("%+v", sum)
	}
}

func TestResumeAfterInterruption(t *testing.T) {
	f := &fakeForum{posts: []int{1, 2, 3, 4, 5}, stopAt: "topic=7.4"}
	a := setup(t, f)
	if _, err := a.Run(context.Background(), topic, false); !errors.Is(err, forum.ErrNetwork) {
		t.Fatalf("err = %v", err)
	}
	f.requests, f.stopAt = nil, ""
	if sum := run(t, a); sum.PostsAdded != 1 || sum.PostsArchived != 5 {
		t.Fatalf("%+v", sum)
	}
	if f.count("topic=7.0") != 1 { // only the print view
		t.Errorf("read the first page again: %v", f.requests)
	}
}

func has(t *testing.T, a *Archiver, id int64) bool {
	t.Helper()
	found, err := a.Store.HasPost(context.Background(), topic, id)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// Posts deleted on the forum stay in the archive, and must not make up for
// others that are missing.
func TestDeletedPostsDoNotHideMissingOnes(t *testing.T) {
	f := &fakeForum{posts: []int{10, 20, 30, 40, 50, 60, 70}}
	a := setup(t, f)
	run(t, a)
	f.posts = []int{10, 25, 40, 50, 60, 70} // 20 and 30 removed, 25 moved in
	if sum := run(t, a); !has(t, a, 25) || sum.PostsArchived != 8 {
		t.Fatalf("%+v", sum)
	}
}

func TestPostDeletedWhileReading(t *testing.T) {
	f := &fakeForum{posts: []int{1, 2, 3, 4, 5, 6}}
	f.onPage = func(url string) {
		if strings.HasSuffix(url, "?topic=7.0") {
			f.posts = []int{1, 3, 4, 5, 6} // 3 is now in the page already read
		}
	}
	a := setup(t, f)
	if _, err := a.Run(context.Background(), topic, false); !errors.Is(err, ErrIncomplete) {
		t.Fatalf("err = %v", err)
	}
	f.onPage = nil
	if run(t, a); !has(t, a, 3) {
		t.Error("the skipped post was not recovered")
	}
}

// Sync has no print view to compare with when it only reads the last page, so
// an interrupted repair must not look complete.
func TestInterruptedRepairIsNotComplete(t *testing.T) {
	f := &fakeForum{posts: []int{10, 20, 30, 40, 50, 60, 70}}
	a := setup(t, f)
	run(t, a)
	f.posts, f.stopAt = []int{10, 25, 40, 50, 60, 70}, "?topic=7.0"
	if _, err := a.Run(context.Background(), topic, false); !errors.Is(err, forum.ErrNetwork) {
		t.Fatalf("err = %v", err)
	}
	f.stopAt = ""
	if _, err := a.Sync(context.Background(), topic); err != nil || !has(t, a, 25) {
		t.Errorf("sync did not finish the repair: %v", err)
	}
}

// Reading several pages can skip a post too, so Sync checks them.
func TestSyncChecksLongReads(t *testing.T) {
	f := &fakeForum{posts: []int{1, 2}}
	a := setup(t, f)
	run(t, a)
	f.posts = []int{1, 2, 3, 4, 5, 6, 7}
	f.onPage = func(url string) {
		if strings.HasSuffix(url, "?topic=7.2") {
			f.posts = []int{1, 2, 3, 5, 6, 7} // 5 is now in the page already read
		}
	}
	if _, err := a.Sync(context.Background(), topic); !errors.Is(err, ErrIncomplete) {
		t.Fatalf("err = %v", err)
	}
	f.onPage = nil
	if _, err := a.Sync(context.Background(), topic); err != nil || !has(t, a, 5) {
		t.Errorf("the skipped post was not recovered: %v", err)
	}
}

func TestSafeName(t *testing.T) {
	for in, want := range map[string]string{
		"../../etc/pass wd.JPG": "etc_pass_wd.jpg",
		"":                      "file.png",
		"a%20b.png":             "a_b.png",
	} {
		if got := safeName(in, "image/png"); got != want {
			t.Errorf("safeName(%q) = %q, want %q", in, got, want)
		}
	}
}

type recorder struct{ messages, briefs []string }

func (r *recorder) Progress(message, brief string) {
	r.messages, r.briefs = append(r.messages, message), append(r.briefs, brief)
}
func (r *recorder) Warn(message string) { r.messages = append(r.messages, "warn: "+message) }
func (r *recorder) Fail(message string) { r.messages = append(r.messages, "fail: "+message) }

func TestReportsProgress(t *testing.T) {
	a := setup(t, &fakeForum{posts: []int{1, 2}, broken: "/2.png"})
	r := &recorder{}
	a.Reporter = r
	run(t, a)
	got := strings.Join(r.messages, "\n")
	want := "reading topic 7 from post 1\ndownloading https://img.test/1.png\n" +
		"downloading https://img.test/2.png\nfail: https://img.test/2.png: HTTP 404"
	if got != want {
		t.Errorf("messages:\n%s", got)
	}
	if last := r.briefs[len(r.briefs)-1]; last != "downloading 2/2  https://img.test/2.png" {
		t.Errorf("brief = %q", last)
	}
}
