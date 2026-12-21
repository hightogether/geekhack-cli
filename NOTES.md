# Notes

## Forum behaviour (checked December 2026, SMF 2.0.15.10)

- Thread pages (`topic=ID.OFFSET`, 50 posts each for guests) are the only source
  with post IDs, images and attachments. SMF rounds OFFSET down to a page.
- The print view (`action=printpage;topic=ID.0`) lists the whole thread in one
  request, without post IDs or images. It is used to check the post count.
- The SMF feed (`action=.xml;type=smf;board=70`) names both the poster and the
  thread starter and filters by board. It truncates bodies and lists recent
  posts, not new threads. The RSS feed has no author.
- A missing or private topic returns HTTP 200 with a login page.
- Guests see US Central time. Recent posts still show the full date.
- Without a cookie, links carry `PHPSESSID`.
- `robots.txt` disallows nothing.

## Decisions

- Dependencies: `modernc.org/sqlite` (SQLite without CGO, with FTS5),
  `github.com/PuerkitoBio/goquery` (HTML selection) and `golang.org/x/net`
  (HTML tree and character sets). Everything else is the standard library.
- A page that does not match the expected structure is an error. Reply numbers
  must be consecutive within a page, so a post cannot be skipped unnoticed.
- Resuming starts at the page of the last saved post and steps back while that
  page begins with an unknown post (posts were deleted). If the count is still
  short of the print view, the whole thread is read again.
- Image links come from forum members, so private network addresses are refused.
- The database is versioned with `PRAGMA user_version`. A migration is a Go
  function, so it can rebuild data from the saved HTML. `watch` and `new` will add
  more.
- Search uses an FTS5 index over `posts.search_subject` and `posts.search_text`,
  not `body_text`: quotes repeat other messages, links put words like `index` in
  many posts, and every reply repeats the thread title in its subject. Triggers
  keep the index up to date. Changing what gets indexed needs a new migration.
- `search` does not take the process lock unless the database needs upgrading.

## Parser fixtures

`internal/parse/testdata` holds trimmed copies of real pages with user names and
message text replaced. Never commit unmodified pages.

The reference project `Gobluebro/Geekhack-scraper` (MIT) was read for
background; no code was copied.
