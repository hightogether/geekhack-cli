# geekhack-cli

**Unofficial project.** `ghk` is not affiliated with or endorsed by Geekhack.

`ghk` is a read-only command-line tool that archives threads from
[geekhack.org](https://geekhack.org): posts in SQLite, images and public
attachments on disk. It does not browse the forum, log in or post.

## Install

### Download

You do not need Go. Get the archive for your computer and `SHA256SUMS` from the
[releases page](https://github.com/hightogether/geekhack-cli/releases):

| Computer | Archive ends in |
|---|---|
| Mac with Apple silicon (M1 or later) | `macos_arm64.tar.gz` |
| Mac with Intel | `macos_amd64.tar.gz` |
| Linux on Intel or AMD | `linux_amd64.tar.gz` |
| Linux on ARM | `linux_arm64.tar.gz` |
| Windows on Intel or AMD | `windows_amd64.zip` |
| Windows on ARM | `windows_arm64.zip` |

Then open a terminal in the folder with both files. The examples use version
0.1.0: change the names to those of your files. First check that the archive is
the published one, and delete it if it is not. `ghk version` should print the
version you downloaded.

**macOS**

```sh
shasum -a 256 --ignore-missing -c SHA256SUMS    # must say OK
tar -xzf ghk_0.1.0_macos_arm64.tar.gz
cd ghk_0.1.0_macos_arm64
./ghk version
```

**Linux**

```sh
sha256sum --ignore-missing -c SHA256SUMS    # must say OK
tar -xzf ghk_0.1.0_linux_amd64.tar.gz
cd ghk_0.1.0_linux_amd64
./ghk version
```

**Windows** (PowerShell)

```powershell
Get-FileHash ghk_0.1.0_windows_amd64.zip
Select-String windows_amd64 SHA256SUMS    # must show the same hash; case does not matter
Expand-Archive ghk_0.1.0_windows_amd64.zip -DestinationPath .
cd ghk_0.1.0_windows_amd64
.\ghk.exe version
```

To run it as `ghk` from any folder, as in the examples below, move the program to
a folder of your `PATH`.

#### Warnings from macOS and Windows

The programs are not signed with a paid certificate, so your system may stop
them the first time. Check the hash first, then allow only this program and
leave the protections of your system on:

- **macOS** says that it could not verify `ghk`. Close the message without moving
  it to the Trash, open System Settings > Privacy & Security, press **Open
  Anyway** next to the name of `ghk`, and run it again.
- **Windows** may show "Windows protected your PC". Press **More info** and then
  **Run anyway**. If Smart App Control is on, it has no exceptions for a single
  program: build `ghk` from source instead of turning it off.

### Build from source

You need Go 1.27 or later. No C compiler is required.

```sh
git clone https://github.com/hightogether/geekhack-cli.git
cd geekhack-cli
go build -o ghk ./cmd/ghk
```

`ghk version` says `dev` in the programs you build yourself.

## Usage

```sh
ghk archive 114105
ghk archive "https://geekhack.org/index.php?topic=114105.0" --format markdown
ghk search solenoid
ghk watch add 114105
ghk watch
ghk new
ghk version
```

`ghk help` lists the commands and `ghk help <command>` the flags of one.

| Flag of `archive` | Meaning |
|---|---|
| `--data-dir DIR` | Where the archive lives. Default: `ghk-data` in your home folder. |
| `--format json\|markdown` | Also export the thread. |
| `--output FILE` | Export file. Default: `<data-dir>/exports/topic-<id>.<ext>`. |
| `--refresh` | Read every page again and pick up edited posts. |
| `--json` | Print the result as JSON. |

Results go to stdout; progress and errors go to stderr. In a terminal, progress
takes one line that updates, with warnings and failures kept above it; redirected,
it is one line per message.

Running the command again only adds what is new. An interrupted run continues
where it stopped, and files that failed are tried again. Posts deleted on the
forum stay in your archive. Edits to replies you already have are only picked up
with `--refresh`; `watch` also picks up those of the opening post. See
[Edited posts](#edited-posts) for what happens to the previous text.

A file that cannot be downloaded does not stop the run: it is recorded and listed
in the summary.

### Colors

In a terminal, titles are bold, authors are colored (the thread starter
differently, and always marked `(starter)`), dates and links are dimmed, search
matches are highlighted, new posts are green, warnings yellow and errors red.
Only the basic terminal colors are used, so they follow your theme.

Turn them off with `--no-color`, on any command, or by setting the
[`NO_COLOR`](https://no-color.org) environment variable:

```sh
ghk search solenoid --no-color
NO_COLOR=1 ghk watch
```

There is also no color when the output is not a terminal (each of stdout and
stderr on its own), when `TERM` is `dumb`, or on consoles that cannot show it,
such as old versions of Windows. Git Bash on Windows (mintty) is not recognised
as a terminal. `--json` and exported files never have color.

Text from the forum is cleaned before it is shown: control characters, escape
sequences and characters that reverse the direction of text are removed, so a
message cannot take over your terminal.

### Search

`ghk search <text>...` looks in the subjects and content of what you archived. It
never uses the network. Each result shows the thread, author, date, an excerpt and a
link to the post. Matches are highlighted, or put between brackets when there is
no color. Newest posts first.

```sh
ghk search solenoid --topic 114105 --op
ghk search HHKB bezels --author Havattack --limit 5
ghk search -- -40%
```

| Flag of `search` | Meaning |
|---|---|
| `--topic ID\|URL` | Only this thread. |
| `--author NAME` | Only posts by this user (not case sensitive). |
| `--op` | Only posts by the thread starter. |
| `--limit N` | How many results. Default: 20. |
| `--data-dir DIR`, `--json` | As in `archive`. |

- Every word must appear, in any order. Quotes, hyphens and other symbols are
  plain text, not operators. Put `--` before text that starts with a dash; flags
  go before it.
- English word endings are ignored: `solenoid` also finds `solenoids`.
- Quoted messages, web addresses and the automatic `Re:` subjects are not
  searched, so a message is not found once per reply to it.
- Posts archived by an older `ghk` are searchable too. The database is upgraded
  the first time, without downloading anything.

### Watch threads

```sh
ghk watch add 114105          # follow a thread
ghk watch add 101077 --op     # only report what its starter writes
ghk watch                     # check every followed thread once, then exit
ghk watch list
ghk watch remove 101077       # stop following; the archive is kept
```

`watch add` saves the posts of the thread and counts them as seen. Each `ghk
watch` then shows the posts written since the previous one, even if you ran
`archive` in between, and says when the opening post was edited. Running
`watch add` again on a followed thread only changes `--op`; the edit notice is
shown with or without it.

New posts are saved, so `search` finds them. Images and attachments are not
downloaded by `watch`; the next `archive` of the thread gets them. All forms
accept `--data-dir` and `--json`.

`ghk` does not stay running or send notifications. To check every morning with
cron:

```
0 9 * * * /path/to/ghk watch >> "$HOME/ghk-watch.log" 2>&1
```

A thread that fails does not stop the others and is listed in the summary. The
exit code is that of the failure, or 1 if threads failed in different ways. A
block or CAPTCHA stops the whole run.

A quiet thread costs two requests (one if it has a single page), however long it
is. One more is made when the new posts take several pages.

Not noticed: edits to replies (use `archive --refresh`), and old posts that a
moderator moves into a thread, which are saved but not announced.

### New threads

```sh
ghk new               # threads created since the last check
ghk new --board gb    # only Group Buys (ic: only Interest Checks)
```

It lists the new threads of both boards, newest first, with title, author, date
and link, ready for `archive` or `watch add`, and exits. It accepts `--data-dir`
and `--json`. It reads one list per board: threads are not opened or downloaded.

- The first check of a board shows its 5 latest threads; the rest count as seen.
- An older thread that a moderator moves into a board is marked `(moved here)`.
  The `MOVED:` notices left behind are not listed.
- After a long absence it asks for the longest list the forum gives (255
  threads), and warns if even that may have left some out.
- A thread is marked as seen only after it is shown.

To check every morning with cron, a few minutes apart from `ghk watch`, as only
one `ghk` can use a data folder at a time:

```
15 9 * * * /path/to/ghk new >> "$HOME/ghk-new.log" 2>&1
```

A board that fails does not stop the other; exit codes are as in `watch`.

### What gets saved

- Every post: ID, author, dates, subject, content and the original HTML of the
  post (without the session ID).
- Images inside posts, including those hosted elsewhere, and public attachments
  at full size. Signatures, avatars, smileys and theme icons are skipped.

```
ghk-data/
  ghk.db          SQLite database
  files/<topic>/  images and attachments
  exports/        JSON and Markdown exports
```

Forum times are shown to guests in US Central time; `ghk` stores them in UTC.

#### Edited posts

When an edited post is saved again, the archive shows the new version and keeps
the previous one, with its images, in the `post_revisions` table of `ghk.db`.
`search` and the exports only use the latest version. To read the old ones of a
post, for example with the `sqlite3` program:

```sh
sqlite3 ~/ghk-data/ghk.db "SELECT replaced_at, body_text FROM post_revisions WHERE post_id = 3073179"
```

Versions replaced before this existed cannot be recovered.

### Exit codes

| Code | Meaning |
|---|---|
| 0 | Success, even if some files failed |
| 1 | Other error, including a data folder already in use |
| 2 | Wrong usage |
| 3 | Topic missing or not visible without logging in |
| 4 | Network or server error after retries |
| 5 | A page did not have the expected structure |
| 6 | Blocked, or a CAPTCHA was shown |
| 7 | Some posts the forum lists could not be archived |
| 130 | Interrupted |

## Request limits

`ghk` is meant to be gentle with the forum:

- At most one request per second to geekhack.org (and to each image host), one
  at a time. Only one `ghk` process can use a data folder.
- Errors 429 and 5xx are retried with a growing delay, then it gives up. A server
  that fails to deliver 3 files in a row is left alone until the next run.
- A block or CAPTCHA stops the run. There is no attempt to get around it. One
  file that the forum refuses is listed as failed; two in a row count as a block.
- Only the threads you ask for, and by `new` the list of new threads of two
  boards, are read. There is no crawling.
- The User-Agent names the project and links to this repository.

Please respect the forum and its members: posts and pictures belong to their
authors.

## Development

```sh
go build ./... && go vet ./... && go test ./...
```

GitHub runs these checks, `gofmt` and `go mod tidy -diff` on macOS, Linux and
Windows for every push and pull request to `main`, and builds `ghk` without CGO
for Intel and ARM on all three. It also packs the archives, without publishing
them; that only happens with a version tag.

Tests never contact Geekhack. See [NOTES.md](NOTES.md) for how the forum behaves
and why things are built this way.

## License

[MIT](LICENSE). It covers the code of `ghk`, not what you archive with it: posts and
pictures belong to their authors.
