# Neighborhood website

A simple website for a neighborhood association or similar group. It runs in a
container and is designed for other groups to set up and customize their own copy.

Status: early development. The site currently serves a single static page with
placeholder content and a sample calendar feed (`/calendar.ics`).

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

## Logs

`docker compose logs` shows the web server's logs. To protect visitors' privacy, the
access log records only the date and time, the visitor's IP address with its last part
removed (for example `203.0.113.0`), the page requested without any query string, the
response status, size and time, the name of the site the visitor came from, and the
browser's identifier. The error log records refused requests (such as a disallowed
method) with the full IP address, for spotting attacks; requests for missing files
appear only in the access log. Docker keeps at most 3 log files of 10 MB each.

## Run the tests

The tests check the HTML, CSS and SVG files, the links within the site, the GitHub
workflows (for mistakes and security problems), the Dockerfiles (best practices), the site's responses (status codes,
security headers and request limits), and accessibility (axe-core in a headless
browser, in light and dark mode). They run in containers
with no internet access.

First download the test tools and build the site (needs the internet):

```sh
docker compose -f compose.yaml -f tests/compose.yaml pull --ignore-buildable
docker compose -f compose.yaml -f tests/compose.yaml build --pull
```

Then run the tests (offline):

```sh
docker compose -f compose.yaml -f tests/compose.yaml run --rm --pull never html &&
  docker compose -f compose.yaml -f tests/compose.yaml run --rm --pull never links &&
  docker compose -f compose.yaml -f tests/compose.yaml run --rm --pull never workflows &&
  docker compose -f compose.yaml -f tests/compose.yaml run --rm --pull never workflow-security &&
  docker compose -f compose.yaml -f tests/compose.yaml run --rm --pull never dockerfiles &&
  docker compose -f compose.yaml -f tests/compose.yaml run --rm --pull never http &&
  docker compose -f compose.yaml -f tests/compose.yaml run --rm --pull never a11y
```

The command prints a summary and exits with an error if any test fails. The tests
run their own copy of the site, separate from one started with `docker compose up`,
and never download anything. The test containers run as an unprivileged user, so
`site/` and `tests/` must be readable by other users (the default for a git
checkout).

To remove the test containers and network afterward:

```sh
docker compose -f compose.yaml -f tests/compose.yaml down
```

GitHub runs the same setup and tests on every pull request
(`.github/workflows/ci.yml`). There, the accessibility image is built with GitHub's
build cache.

## Known-vulnerability scan

The CI workflow also checks the site image, the test packages in `tests/a11y/` and the
container settings for known security problems, using Trivy. It needs the internet to
download Trivy's vulnerability database (about 150 MB), so it runs on GitHub (on every
pull request and every Monday), not with the offline tests. `tests/.trivyignore` lists
known problems accepted for now, each with an expiry date.

## Security defaults

The container runs as a non-root user with a read-only file system, no Linux
capabilities, and memory and process limits. The web server allows only GET and HEAD
requests, hides its version, and sends security headers (including a Content
Security Policy) on every response.

To report a security problem, see `SECURITY.md`.

## Contributing

See `CONTRIBUTING.md`. Changes are listed in `CHANGELOG.md`.

## License

The code and content in this repository are under the BSD Zero Clause license
(0BSD): you can use, copy, change and share them for any purpose, with no
conditions. See `LICENSE`.

Other material, under its own terms:

- `site/images/hero-*.jpg`: "A sidewalk lined with fallen leaves winds through a
  quiet neighborhood" by David Fallas, from the WordPress Photo Directory
  (https://wordpress.org/photos/photo/906a602983/), CC0. `hero-768.jpg` is the
  directory's 768-pixel download, unchanged; `hero-1024.jpg` is its 1536-pixel
  download resized to 1024 pixels wide. Placeholder; replace both with your own
  neighborhood photo.
- The site's container image is built on the nginx image (nginx is under a
  BSD 2-clause license, https://nginx.org/LICENSE). It isn't part of this
  repository. If you publish a built image, include nginx's copyright notice
  with it.
- The test tools run from container images under their own licenses and aren't
  part of this repository or the site: Hurl (Apache-2.0), Nu Html Checker (MIT),
  lychee (Apache-2.0 or MIT), and, in the accessibility test image built from
  `tests/a11y/`, Playwright (Apache-2.0), axe-core (MPL-2.0) and Chromium
  (BSD-3-Clause), on the official Node.js image.
- The GitHub workflow uses actions and images under their own licenses, not part of
  this repository: actions/checkout (MIT), docker/setup-buildx-action and
  docker/build-push-action (Apache-2.0), and Trivy (Apache-2.0).
- The workflow checks run from container images: actionlint (MIT; its image includes
  ShellCheck, GPL-3.0, and pyflakes, MIT), zizmor (MIT) and Hadolint (GPL-3.0).
