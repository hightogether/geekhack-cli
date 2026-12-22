# Notes

## Forum behaviour (checked December 2026, SMF 2.0.15.10)

- Thread pages (`topic=ID.OFFSET`, 50 posts each for guests) are the only source
  with post IDs, images and attachments. SMF rounds OFFSET down to a page.
- The print view (`action=printpage;topic=ID.0`) lists the whole thread in one
  request, without post IDs or images, but with the same dates as the thread
  pages. It is used to find out whether posts are missing.
- The SMF feed (`action=.xml;type=smf;board=70`) names both the poster and the
  thread starter and filters by board. It truncates bodies and lists recent
  posts, not new threads. The RSS feed has no author.
- The news feed (`action=.xml;sa=news;type=smf;board=70;limit=50`, at most 255)
  lists the newest threads of a board by creation: topic ID, subject and author
  as HTML, and creation date. It has no reply count and no locked or sticky flag.
  About 10 KB compressed for 50 threads.
- A board page (`board=70.0;sort=first_post;desc`) has reply counts and flags,
  but only the date of the last post, not of creation. Stickies come first.
- A thread moved out of a board can leave a new `MOVED: ...` thread behind (SMF
  behaviour; none was seen in the lists read).
- A missing or private topic returns HTTP 200 with a login page.
- Guests see US Central time. Recent posts still show the full date.
- Without a cookie, links carry `PHPSESSID`.
- `robots.txt` disallows nothing.

## Decisions

- Dependencies: `modernc.org/sqlite` (SQLite without CGO, with FTS5),
  `github.com/PuerkitoBio/goquery` (HTML selection), `golang.org/x/net`
  (HTML tree and character sets), and `golang.org/x/term` with `golang.org/x/sys`
  (is it a terminal, how wide, ANSI support on Windows; the standard library
  cannot tell). Everything else is the standard library; colors are written by
  hand in `internal/ui`.
- Commands say what a text is and `internal/ui` paints it. Without color the
  words are the same, except that search matches get brackets.
- Forum text is cleaned (`internal/safetext`) where it is printed, not when
  saved, so the archive and exports keep what was written. `--json` escapes what
  the encoder leaves raw, which does not change its values.
- Search marks matches with a random text, so brackets in a message are not
  taken for matches. The `snippet` of `--json` still uses brackets.
- A page that does not match the expected structure is an error. Reply numbers
  must be consecutive within a page, so a post cannot be skipped unnoticed.
- Resuming starts at the page of the last saved post and steps back while that
  page begins with an unknown post (posts were deleted). If a date of the print
  view is not in the archive, the whole thread is read again. Counting posts is
  not enough: deleted ones stay in the archive and would make up for missing ones.
- Post IDs are unique in the whole forum, and moderators merge and split threads.
  A post found in a thread belongs to it from then on, even if it was archived in
  another one.
- Many old pictures are on servers that are gone. After 3 files in a row that
  fail after their retries, the rest of that server are recorded as failed without
  trying, and a name that does not exist is not retried. With 200 pictures of one
  such server this saves about half an hour of waiting, or hours if it times out.
- A 403 from the forum is a block, except for a single file without signs of a
  CAPTCHA: a post can link to a picture nobody may see, and it would stop every
  run at the same place.
- Image links come from forum members, so private network addresses are refused,
  also when they are not sent through a proxy that is set up. A proxy looks up
  names by itself, so behind one only links with a plain address can be checked.
- The database is versioned with `PRAGMA user_version`. A migration is a Go
  function, so it can rebuild data from the saved HTML.
- Search uses an FTS5 index over `posts.search_subject` and `posts.search_text`,
  not `body_text`: quotes repeat other messages, links put words like `index` in
  many posts, and every reply repeats the thread title in its subject. Triggers
  keep the index up to date. Changing what gets indexed needs a new migration.
- `search` does not take the process lock unless the database needs upgrading.
- `watch` skips the print view, which grows with the thread (about 76 KB
  compressed for 245 posts). A complete archive reads from its last page: if the
  first post there has the reply number saved for it, nothing before it was
  removed or moved, and the last reply number gives the total. Otherwise the
  whole thread is read again, once. If several pages were read, the print view is
  checked after all, as a post deleted meanwhile moves another one to a page
  already read.
- Saving a post again keeps the version it replaces (`post_revisions`), as authors
  can empty a post and `watch` saves the opening one on every check. Only a
  change of subject, text or files counts: the saved HTML has view counters.
- Edits of the opening post are found by comparing subject, text and files with
  the copy last shown, kept in `watches`. "Last Edit" alone is not enough, as SMF
  can omit it for quick edits. Parsed text was identical across two reads of the
  same pages.
- New posts are those with a higher post ID than the last one shown, and are only
  marked as seen after they are printed.

- `new` uses the news feed, one request per board. It keeps the IDs of the
  threads seen (`boards`, `board_topics`). Topic IDs grow with creation, so an
  unseen ID between seen ones is a thread moved into the board, and one below
  all of them only came into view because others were deleted. If a full list
  has no ID as old as the newest seen, threads may be missing: it asks for 255,
  and warns if that is still not enough.

## Automatic checks

- `.github/workflows/ci.yml` tests on macOS, Linux and Windows, all on Intel. ARM
  is only compiled. macOS moved from `macos-latest` (ARM) to `macos-26-intel` in
  December 2026 because GitHub had no free ARM Macs and cancelled every run.
- Go comes from the version in `go.mod`. Actions are official ones pinned to a
  commit, with the version in a comment, and can only read the repository. The
  exception is the job of `release.yml` that creates the draft.
- `.gitattributes` keeps LF line endings, as `gofmt` rejects the CRLF that Git on
  Windows would write.

## Published binaries

- Pushing a tag `v*` runs `.github/workflows/release.yml`: the checks of `ci.yml`,
  then the archives, then a draft release. A person publishes the draft by hand.
  `ci.yml` also rehearses the packing on every push, without publishing.
- `go run ./tools/release -tag v1.2.3` writes the six archives and `SHA256SUMS` to
  `dist/`, which must be empty. It publishes nothing. It uses only the standard
  library and `go` itself.
- The version comes from the tag, without the `v`, and is set when linking
  (`internal/cli.version`); `ghk version` and the User-Agent both use it. The tool
  runs the binary made for its own system and stops if it says another version.
- Each archive has the licenses of the libraries in that binary, which differ by
  system, and of Go, whose runtime is part of it. A library without a license file
  stops the build.
- Archives carry no user name or local folder, and are dated by the commit, so
  the same commit and version of Go give the same files.
- Binaries are not signed with a paid certificate. The README explains how to
  allow this one program, never how to turn off a protection.

## Interrupted downloads (tried against the forum, December 2026)

Topic 101077 (92 posts, 24 files) was stopped with Ctrl-C and later with
`kill -9` while a file was being written. Running `archive` again finished it:
every file matched its recorded hash and no temporary file was left. A killed run
can leave a `.part` file until that download is tried again.

## Parser fixtures

`internal/parse/testdata` holds trimmed copies of real pages with user names and
message text replaced. Never commit unmodified pages.

The reference project `Gobluebro/Geekhack-scraper` (MIT) was read for
background; no code was copied.
