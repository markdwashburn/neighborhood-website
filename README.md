# Neighborhood website

A simple website for a neighborhood association or similar group. It runs in a
container and is designed for other groups to set up and customize their own copy.

Status: early development. The site is a single home page: the group's name and
introduction, a photo, upcoming events with a calendar feed (`/calendar.ics`), news
and social media links. Sections without content are left out. The content is kept in
a database, filled from a content folder the first time the site starts. People can
sign in to an editor at its own address, with a password and an authenticator app,
and change the text, events and news there. Changing the photo there comes later.

## Requirements

- Docker with Docker Compose.

No outside services are needed to run the site. To host the code on GitHub with its
automated tests, see `docs/github.md`.

## Use a release

To run a tested version, check out the newest release instead of `main` (which can
change at any time). Releases are listed on the repository's Releases page:

```sh
git checkout "$(git describe --tags --abbrev=0)"
```

## Run it locally

From the project folder:

```sh
docker compose up -d --build
```

The site is at http://localhost:8080, and its editor at http://edit.localhost:8080
(see "Sign in to the editor"). Both listen only on your own computer (127.0.0.1), not
on your network.

To see its log output:

```sh
docker compose logs
```

To stop it:

```sh
docker compose down
```

Don't add `-v` to that command on a site whose content you want to keep: it deletes
the site's database and images (see "Back up and restore").

It starts with sample content for a made-up neighborhood, from `content/`.

## Use your own content

The site keeps its content in a database (a single file, in the Docker volume named
`data`, with the images beside it). The first time the site starts, it fills the
database from a content folder: `content.json`, plus the photo it names in an
`images/` folder. Copy `content/` to start your own, then point the site at it with
`CONTENT_DIR`:

```sh
CONTENT_DIR=/path/to/my-content docker compose up -d --build
```

After that first start, the database is what counts: changing the content folder
does nothing by itself. To replace the site's content with the folder's, import it,
then build the pages again:

```sh
CONTENT_DIR=/path/to/my-content docker compose run --rm app import
docker compose run --rm app render
```

The import replaces all the content, or none of it if the folder has a problem. The
database keeps the earlier content as history. To only check a content folder,
without changing anything:

```sh
CONTENT_DIR=/path/to/my-content docker compose run --rm app check
```

To get the site's content back out as a content folder (a tar archive of
`content.json` and `images/`):

```sh
docker compose run --rm -T app export > my-content.tar
```

Keep the content folder readable by other users (the default for files you create):
the program that builds the pages runs as its own user.

`content.json` holds these fields. Only `schemaVersion` and `siteName` are required:

| Field | Required | What it is |
| --- | --- | --- |
| `schemaVersion` | Yes | The content format's version: `2` |
| `siteName` | Yes | The site's name, at the top of every page |
| `organizationName` | No | The group's name, in the footer |
| `tagline` | No | A short line under the site's name |
| `description` | No | A one-sentence summary for search engines |
| `intro` | No | The introduction: one text, with light formatting (see below) |
| `siteUrl` | With events | The site's address, starting with `https://` |
| `timeZone` | With events | The neighborhood's time zone, such as `America/New_York` |
| `photo` | No | `file`, `alt` (required), `caption` and `credit` (`text`, `url`) |
| `events` | No | A list, each with `title`, `start`, and optionally `end` and `location` |
| `news` | No | A list, each with `date`, `title` and optionally `summary` |
| `social` | No | The addresses of the group's `facebook` and `instagram` pages |

- **Photo:** a JPEG or PNG in `images/`, at most 2 MB, about 1024 pixels wide. The
  alt text describes the photo for people who can't see it.
- **Times:** events use local time in the `timeZone`, such as `2027-01-07T19:00`;
  news uses dates, such as `2026-12-10`. The page shows the next 10 events and the 10
  newest news items; the calendar feed has every event.
- **Formatting:** `intro` and a news item's `summary` are written in Markdown, limited
  to what keeps pages tidy and accessible: paragraphs (separated by an empty line),
  `**bold**`, `*italic*`, bulleted and numbered lists, links written as
  `[text](https://example.org)` (`https://` and `mailto:` only), and subheadings
  (lines that start with `## `). Anything else (HTML, images, tables, code, quotes,
  other heading levels) is refused with a message. Other fields are plain text.
- **Limits:** names and titles up to 150 characters, the introduction and each
  summary up to 10,000, and up to 100 items in each list. Links must start with
  `https://`.

If the content has a problem, nothing is built, and the log says what's wrong:

```sh
docker compose logs app
```

For example, `content.json: events[2].start: must look like 2027-01-07T19:00`. List
items are counted from 0, so `events[2]` is the third event. If the site was already
running, it keeps serving its earlier pages; otherwise it doesn't start.

## Sign in to the editor

The editor is where people sign in to work on the site. It has its own address: the
site's name with `edit.` in front, so `http://edit.localhost:8080` on your own
computer. Signing in takes an email address, a password and a six-digit code from an
authenticator app (any app that supports the usual TOTP codes).

Nobody can sign up by themselves. To add the first admin, with the site running:

```sh
docker compose run --rm app create-admin -email sam@example.org -name "Sam Example"
```

It prints a link that works once, for one hour. At that link the person chooses a
password (at least 12 characters), sets up their authenticator app, and gets ten
recovery codes to keep for when the app isn't at hand. Running the command again
before they've finished prints a new link and cancels the old one.

If an admin loses both their authenticator and their recovery codes, or forgets
their password, start their sign-in over. This removes their password, authenticator
and recovery codes, signs them out everywhere, and prints a new link:

```sh
docker compose run --rm app create-admin -reset -email sam@example.org
```

For a site with its own address, set `EDITOR_URL` to the editor's address, such as
`EDITOR_URL=https://edit.example.org`, wherever you start the site: the links are
made from it, and the editor answers only under that name. The editor must be served
over HTTPS: browsers don't send its sign-in cookie over a plain connection, except on
your own computer.

Signing in is slowed down after repeated failures, for the account and for the
address they come from. Sessions end after 2 hours without use, and 8 hours after
signing in.

The limit per address counts the address the web server sees. Behind a proxy (the
HTTPS server in front of a real site, for example), that is the proxy's address for
every visitor, so all visitors share one limit: enough requests from anyone can make
the sign-in page answer "too many requests" for everyone, for as long as they keep
coming. This app doesn't yet have a setting for taking the visitor's address from a
proxy.

## Edit the content

After signing in, the editor lists the site's general text (name, tagline,
introduction, social media links), its events and its news. Open one to change it, or
add an event or a news item.

- **Save draft** keeps your changes without showing them on the site. The page then
  shows how the formatted text will look.
- **Save and publish** puts them on the site, which is rebuilt right away.
- **Discard this draft** drops unpublished changes; **Take off the site** removes an
  event or news item from the site and keeps it as a draft.
- **History** lists every saved version of an item, with who saved it and when. Copying
  an earlier version makes it the draft; publish it to put it back on the site.

A form with a problem saves nothing and says what to fix. If two people edit the same
item, the second save is refused instead of overwriting the first: open the item
again and make the changes to the newer version. A change is published only if the
whole site still passes its checks with it; otherwise it stays a draft.

Every signed-in person can edit and publish. The photo, the site's address and the
time zone can't be changed in the editor yet: use a content folder and `import` for
those. Importing a content folder replaces what's on the site, including text
changed in the editor, and drops every draft (the versions stay in the database).

## Back up and restore

The site's content and its editors' accounts exist only in the `data` volume: the
database and the images.
Unlike the finished pages, it can't be rebuilt, so back it up, and keep the backups
somewhere other than the computer the site runs on.

To write a backup (a tar archive of the database and the images) while the site is
running:

```sh
docker compose run --rm -T app backup > backup.tar
```

The backup is a consistent copy even if the content changes while it runs. Keep
backups private: the database holds more than the site shows, including earlier
versions of the content, items that were taken off the site, and the editors' names,
email addresses and sign-in records. Passwords and recovery codes are stored only as
hashes, and authenticator secrets only encrypted.

To replace the site's content and accounts with a backup's, stop the editor first,
then start it again, which also builds the pages. A restore refuses to run while the
editor is running:

```sh
docker compose stop app
docker compose run --rm -T app restore < backup.tar
docker compose start app
```

The restore checks the backup first (only the files a backup holds, an undamaged
database with the tables this app creates, valid content) and changes nothing if any
check fails. If it's interrupted, run it again with the same backup.

The key that encrypts the authenticator secrets is in its own volume, `keys`, and
isn't in the backup, so that a copy of a backup can't produce sign-in codes. Back the
`keys` volume up separately if you want to move the site to another computer without
anyone setting up their authenticator again. Without the key, people can still sign
in with a recovery code, and an admin's sign-in can be started over (see "Sign in to
the editor").

`docker compose down -v` deletes the `data` and `keys` volumes, and with them the
content and accounts. Plain `docker compose down` keeps them.

## Logs

`docker compose logs` shows what the page builder reported (the site's name, or any
problems with the content), the editor's log and the web server's logs. The editor
writes one line for each sign-in, failed sign-in, change to the content and refused
request, naming the person by their number in the database, never by password, code
or the text they wrote. If `docker compose up` says
that `app` is unhealthy, `docker compose logs app` shows what stopped it, such as a
problem in the content or in `EDITOR_URL`. To protect visitors' privacy, the
access log records only the date and time, the visitor's IP address with its last part
removed (for example `203.0.113.0`), the page requested without any query string, the
response status, size and time, the name of the site the visitor came from, and the
browser's identifier. The error log records refused requests (such as a disallowed
method) with the full IP address, for spotting attacks; requests for missing files
appear only in the access log. Docker keeps at most 3 log files of 10 MB each.

## Run the tests

The tests check the app's Go code (formatting, common mistakes, unit tests
and linters), the HTML, CSS and SVG files, the links within the site, the GitHub
workflows (for mistakes and security problems), the Dockerfiles (best practices), the
site's and the editor's responses (status codes, security headers, caching and
request limits), and accessibility of the site's pages and the editor's sign-in page (axe-core in a
headless browser, in light and dark mode). They run in
containers with no internet access.

The site-level tests run on two test sites, rendered by the tests themselves: one from
the sample content in `content/`, and one from `tests/content-minimal/`, which has
only the required content, to check that sections without content are left out
cleanly. Each test site starts with an empty database, kept in memory, and keeps
running between tests; the first line of the test commands below removes the test
sites of an earlier run, so the tests always show the content folders as they are now.

The commands below set `COMPOSE_FILE`, which tells Docker Compose to use the site's
file together with the test file. The parentheses keep that setting to these commands.

First download the test tools and build the site (needs the internet):

```sh
(
  export COMPOSE_FILE=compose.yaml:tests/compose.yaml
  docker compose pull --ignore-buildable && docker compose build --pull
)
```

Then run the tests (offline):

```sh
(
  export COMPOSE_FILE=compose.yaml:tests/compose.yaml
  docker compose down -v
  for test in go go-lint html links links-minimal workflows workflow-security \
      dockerfiles http a11y a11y-minimal; do
    docker compose run --rm --pull never "$test" || { echo "FAILED: $test"; exit 1; }
  done
)
```

It stops at the first test that fails, names it, and exits with an error. The tests
run their own copy of the site, separate from one started with `docker compose up`,
and never download anything. The test containers run as an unprivileged user, so
`app/`, `content/` and `tests/` must be readable by other users (the default for a
git checkout).

To remove the test containers, network and test sites afterward:

```sh
docker compose -f compose.yaml -f tests/compose.yaml down -v
```

GitHub runs the same setup and tests on every pull request
(`.github/workflows/ci.yml`). There, the built accessibility image is kept between
runs and rebuilt only when `tests/a11y/` changes.

## Known-vulnerability scan

The CI workflow also checks both site images, the test packages in `tests/a11y/` and
the container settings for known security problems, using Trivy, and the app's
Go code using govulncheck. Both need the internet to download their vulnerability
databases (Trivy's is about 150 MB), so they run on GitHub (on every pull request and
every Monday), not with the offline tests. `tests/.trivyignore` lists
known problems accepted for now, each with an expiry date.

## Security defaults

Both containers run as non-root users with read-only file systems, no Linux
capabilities, and memory and process limits. The app, which builds the pages and
runs the editor, can be reached only by the web server and has no way out to the
internet; it runs on a minimal image with no shell, and reads the content folder
read-only. It checks all the content before building anything (sizes, formats, and
links that must use `https://`), and escapes text so that content can't add HTML or
scripts to the pages. Only it can write the finished pages; the web server reads
them read-only.

Only the app can read the database and its backups' working
copies (the web server has no access to them). Content is passed to the database as
data, never as part of a command, and is checked again each time it's read back. A
backup is checked before it replaces anything.

The Go libraries the program uses are pinned to exact versions with checksums
(`app/go.mod` and `app/go.sum`); the build downloads them in one step, refuses any
that don't match, and then compiles with no network access.

The web server allows only GET and HEAD requests to the public site, hides its
version, and sends security headers (including a Content Security Policy) on every
response.

The editor:

- **Signing in** needs a password and an authenticator code. Passwords are stored as
  Argon2id hashes; authenticator secrets are encrypted with a key kept outside the
  database; recovery codes, session tokens and sign-up links are stored only as
  hashes. A code works once.
- **Guessing** is slowed down per account (growing waits of up to 15 minutes, never a
  permanent lockout) and limited per address by the web server. The waits apply to
  the right password too, so someone who knows an editor's email address can delay
  that editor's sign-ins by failing on purpose. A failed sign-in gets the same answer
  whatever was wrong, so it doesn't show which accounts exist.
- **Sessions** use a cookie that scripts can't read and that browsers send only to
  the editor, over a secure connection, and never with requests that another website
  started. Forms submitted from another website are refused.
- **Its pages** are never cached, carry their own strict Content Security Policy, and
  are answered only under the editor's own name.
- **A record** is kept in the database of sign-ins, sign-outs, sign-up links, every
  change to the content (drafts saved, published, discarded, taken down, with who
  did it) and every refused request, without passwords, codes or tokens. The web
  server's logs leave out the secret part of sign-up links.

Not protected against: someone who tricks a person into typing their password and a
fresh code into a fake sign-in page.

To report a security problem, see `SECURITY.md`.

## Contributing

See `CONTRIBUTING.md`. Changes are listed in `CHANGELOG.md`.

## License

The code and content in this repository are under the PolyForm Noncommercial
License 1.0.0: you can use, copy, change and share them for any noncommercial
purpose. Commercial use isn't allowed. If you share a copy, changed or not, include
the license and the "Required Notice" line that credits this project. Both are in
`LICENSE`.

Other material, under its own terms:

- `content/images/hero.jpg`: "A sidewalk lined with fallen leaves winds through a
  quiet neighborhood" by David Fallas, from the WordPress Photo Directory
  (https://wordpress.org/photos/photo/906a602983/), CC0: the directory's 1536-pixel
  download resized to 1024 pixels wide. Sample content; use your own neighborhood
  photo.
- The site's container image is built on the nginx image (nginx is under a
  BSD 2-clause license, https://nginx.org/LICENSE). It isn't part of this
  repository. If you publish a built image, include nginx's copyright notice
  with it.
- The page builder's container image holds a program compiled with Go, which
  includes parts of Go's standard library (BSD-3-Clause,
  https://go.dev/LICENSE), on Google's distroless image (Apache-2.0, with
  Debian packages under their own licenses). Neither is part of this repository.
  If you publish a built image, include Go's copyright notice and license with it.
- The compiled program also includes the database engine and the libraries it needs,
  downloaded when the image is built and not part of this repository:
  `modernc.org/sqlite` (BSD-3-Clause, https://pkg.go.dev/modernc.org/sqlite), which
  contains SQLite (public domain) translated to Go; `modernc.org/libc` (which
  includes parts of musl libc, MIT), `modernc.org/mathutil`, `modernc.org/memory`,
  `golang.org/x/sys`, `github.com/google/uuid` and
  `github.com/remyoudompheng/bigfft` (all BSD-3-Clause); and
  `github.com/dustin/go-humanize` (MIT). If you publish a built image, include their
  copyright notices and licenses with it; `modernc.org/sqlite` lists them all in its
  `LICENSE-3RD-PARTY.md`.
- It also includes, for the editor's sign-in: `golang.org/x/crypto` (BSD-3-Clause,
  https://pkg.go.dev/golang.org/x/crypto) for password hashing;
  `github.com/pquerna/otp` (Apache-2.0, https://github.com/pquerna/otp) for
  authenticator codes; and `github.com/boombuler/barcode` (MIT,
  https://github.com/boombuler/barcode) for the QR code. The same applies: if you
  publish a built image, include their copyright notices and licenses with it.
- For formatted text it includes `github.com/yuin/goldmark` (MIT, "Copyright (c) 2019
  Yusuke Inuzuka", https://github.com/yuin/goldmark), under the same condition.
- The page builder is compiled, and its code tested, in the official Go image
  (Go is BSD-3-Clause, on Debian).
- The test tools run from container images under their own licenses and aren't
  part of this repository or the site: Hurl (Apache-2.0), Nu Html Checker (MIT),
  lychee (Apache-2.0 or MIT), and, in the accessibility test image built from
  `tests/a11y/`, Playwright (Apache-2.0), axe-core (MPL-2.0) and Chromium
  (BSD-3-Clause), on the official Node.js image.
- The GitHub workflow uses actions and images under their own licenses, not part of
  this repository: actions/checkout and actions/cache (MIT), Trivy (Apache-2.0), and
  govulncheck (BSD-3-Clause), which it downloads to check the Go code.
- The workflow checks run from container images: actionlint (MIT; its image includes
  ShellCheck, GPL-3.0, and pyflakes, MIT), zizmor (MIT) and Hadolint (GPL-3.0).
- The Go code is checked by golangci-lint (GPL-3.0), from its container image; it
  includes linters under their own licenses, such as Staticcheck (MIT).
