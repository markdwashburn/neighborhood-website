# Neighborhood website

A simple website for a neighborhood association or similar group. It runs in a
container and is designed for other groups to set up and customize their own copy.

Status: early development. The site is a single home page: the group's name and
introduction, a photo, upcoming events with a calendar feed (`/calendar.ics`), news
and social media links. Sections without content are left out. The content is kept in
a database, filled from a content folder the first time the site starts; editing it
in the browser is the next step.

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

The site is at http://localhost:8080. It listens only on your own computer
(127.0.0.1), not on your network.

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
CONTENT_DIR=/path/to/my-content docker compose run --rm render import
docker compose run --rm render
```

The import replaces all the content, or none of it if the folder has a problem. The
database keeps the earlier content as history. To only check a content folder,
without changing anything:

```sh
CONTENT_DIR=/path/to/my-content docker compose run --rm render check
```

To get the site's content back out as a content folder (a tar archive of
`content.json` and `images/`):

```sh
docker compose run --rm -T render export > my-content.tar
```

Keep the content folder readable by other users (the default for files you create):
the program that builds the pages runs as its own user.

`content.json` holds these fields. Only `schemaVersion` and `siteName` are required:

| Field | Required | What it is |
| --- | --- | --- |
| `schemaVersion` | Yes | The content format's version: `1` |
| `siteName` | Yes | The site's name, at the top of every page |
| `organizationName` | No | The group's name, in the footer |
| `tagline` | No | A short line under the site's name |
| `description` | No | A one-sentence summary for search engines |
| `intro` | No | Introduction paragraphs: a list of text |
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
- **Limits:** names and titles up to 150 characters, paragraphs and summaries up to
  2,000, and up to 100 items in each list. Links must start with `https://`.

If the content has a problem, nothing is built, and the log says what's wrong:

```sh
docker compose logs render
```

For example, `content.json: events[2].start: must look like 2027-01-07T19:00`. List
items are counted from 0, so `events[2]` is the third event. If the site was already
running, it keeps serving its earlier pages; otherwise it doesn't start.

## Back up and restore

The site's content exists only in the `data` volume: the database and the images.
Unlike the finished pages, it can't be rebuilt, so back it up, and keep the backups
somewhere other than the computer the site runs on.

To write a backup (a tar archive of the database and the images) while the site is
running:

```sh
docker compose run --rm -T render backup > backup.tar
```

The backup is a consistent copy even if the content changes while it runs. Keep
backups private: the database holds more than the site shows, including earlier
versions of the content and items that were taken off the site.

To replace the site's content with a backup's, then build the pages again:

```sh
docker compose run --rm -T render restore < backup.tar
docker compose run --rm render
```

The restore checks the backup first (only the files a backup holds, an undamaged
database with the tables this app creates, valid content) and changes nothing if any
check fails. Nothing else may change the content while it runs. If it's interrupted,
run it again with the same backup.

`docker compose down -v` deletes the `data` volume, and with it the content. Plain
`docker compose down` keeps it.

## Logs

`docker compose logs` shows what the page builder reported (the site's name, or any
problems with the content) and the web server's logs. To protect visitors' privacy, the
access log records only the date and time, the visitor's IP address with its last part
removed (for example `203.0.113.0`), the page requested without any query string, the
response status, size and time, the name of the site the visitor came from, and the
browser's identifier. The error log records refused requests (such as a disallowed
method) with the full IP address, for spotting attacks; requests for missing files
appear only in the access log. Docker keeps at most 3 log files of 10 MB each.

## Run the tests

The tests check the page builder's Go code (formatting, common mistakes, unit tests
and linters), the HTML, CSS and SVG files, the links within the site, the GitHub
workflows (for mistakes and security problems), the Dockerfiles (best practices), the
site's responses (status codes, security headers, caching and request limits), and
accessibility (axe-core in a headless browser, in light and dark mode). They run in
containers with no internet access.

The site-level tests run on two test sites, rendered by the tests themselves: one from
the sample content in `content/`, and one from `tests/content-minimal/`, which has
only the required content, to check that sections without content are left out
cleanly. Each test run starts both with an empty database, kept in memory, so they
always show the content folders as they are now.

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
the container settings for known security problems, using Trivy, and the renderer's
Go code using govulncheck. Both need the internet to download their vulnerability
databases (Trivy's is about 150 MB), so they run on GitHub (on every pull request and
every Monday), not with the offline tests. `tests/.trivyignore` lists
known problems accepted for now, each with an expiry date.

## Security defaults

Both containers run as non-root users with read-only file systems, no Linux
capabilities, and memory and process limits. The program that builds the pages has no
network access, runs on a minimal image with no shell, and reads the content folder
read-only. It checks all the content before building anything (sizes, formats, and
links that must use `https://`), and escapes text so that content can't add HTML or
scripts to the pages. Only it can write the finished pages; the web server reads
them read-only.

Only the program that builds the pages can read the database and its backups' working
copies (the web server has no access to them). Content is passed to the database as
data, never as part of a command, and is checked again each time it's read back. A
backup is checked before it replaces anything.

The Go libraries the program uses are pinned to exact versions with checksums
(`app/go.mod` and `app/go.sum`); the build downloads them in one step, refuses any
that don't match, and then compiles with no network access.

The web server allows only GET and HEAD requests, hides its version, and sends
security headers (including a Content Security Policy) on every response.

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
