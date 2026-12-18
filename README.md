# Neighborhood website

A simple website for a neighborhood association or similar group. It runs in a
container and is designed for other groups to set up and customize their own copy.

Status: early development. The site is a single home page built from a content
folder: the group's name and introduction, a photo, upcoming events with a calendar
feed (`/calendar.ics`), news and social media links. Sections without content are
left out.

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

It starts with sample content for a made-up neighborhood, from `content/`.

## Use your own content

The pages are built from a content folder: `content.json`, plus the photo it names in
an `images/` folder. Copy `content/` to start your own, then point the site at it with
`CONTENT_DIR`:

```sh
CONTENT_DIR=/path/to/my-content docker compose up -d --build
```

The pages are built once, each time the site starts: after changing the content, run
the same command again. Keep the content folder readable by other users (the default
for files you create): the program that builds the pages runs as its own user.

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

The tests check the renderer's Go code (formatting, common mistakes, unit tests and
linters), the HTML, CSS and SVG files, the links within the site, the GitHub
workflows (for mistakes and security problems), the Dockerfiles (best practices), the
site's responses (status codes, security headers, caching and request limits), and
accessibility (axe-core in a headless browser, in light and dark mode). They run in
containers with no internet access.

The site-level tests run on two test sites, rendered by the tests themselves: one from
the sample content in `content/`, and one from `tests/content-minimal/`, which has
only the required content, to check that sections without content are left out
cleanly.

First download the test tools and build the site (needs the internet):

```sh
docker compose -f compose.yaml -f tests/compose.yaml pull --ignore-buildable
docker compose -f compose.yaml -f tests/compose.yaml build --pull
```

Then run the tests (offline):

```sh
docker compose -f compose.yaml -f tests/compose.yaml run --rm --pull never go &&
  docker compose -f compose.yaml -f tests/compose.yaml run --rm --pull never go-lint &&
  docker compose -f compose.yaml -f tests/compose.yaml run --rm --pull never html &&
  docker compose -f compose.yaml -f tests/compose.yaml run --rm --pull never links &&
  docker compose -f compose.yaml -f tests/compose.yaml run --rm --pull never links-minimal &&
  docker compose -f compose.yaml -f tests/compose.yaml run --rm --pull never workflows &&
  docker compose -f compose.yaml -f tests/compose.yaml run --rm --pull never workflow-security &&
  docker compose -f compose.yaml -f tests/compose.yaml run --rm --pull never dockerfiles &&
  docker compose -f compose.yaml -f tests/compose.yaml run --rm --pull never http &&
  docker compose -f compose.yaml -f tests/compose.yaml run --rm --pull never a11y &&
  docker compose -f compose.yaml -f tests/compose.yaml run --rm --pull never a11y-minimal
```

The command prints a summary and exits with an error if any test fails. The tests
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

The web server allows only GET and HEAD requests, hides its version, and sends
security headers (including a Content Security Policy) on every response.

To report a security problem, see `SECURITY.md`.

## Contributing

See `CONTRIBUTING.md`. Changes are listed in `CHANGELOG.md`.

## License

The code and content in this repository are under the BSD Zero Clause license
(0BSD): you can use, copy, change and share them for any purpose, with no
conditions. See `LICENSE`.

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
