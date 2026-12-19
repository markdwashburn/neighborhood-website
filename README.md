# Neighborhood website

A simple website for a neighborhood association or similar group. It runs in a
container and is designed for other groups to set up and customize their own copy.

Status: early development. The site is a single home page: the group's name and
introduction, a photo, upcoming events with a calendar feed (`/calendar.ics`), news
and social media links. Sections without content are left out. People sign in to an
editor at its own address, with a password and an authenticator app, and change the
text, events and news there. Changing the photo there comes later.

## Requirements

- Docker with Docker Compose.

No outside services are needed to run the site. To host the code on GitHub with its
automated tests, see [Set up a GitHub repository](docs/github.md).

## Run it locally

From the project folder:

```sh
docker compose up -d --build
```

The site is at http://localhost:8080, and its editor at http://edit.localhost:8080.
Both listen only on your own computer (127.0.0.1), not on your network. The site
starts with sample content for a made-up neighborhood, from `content/`.

To see its log output:

```sh
docker compose logs
```

To stop it:

```sh
docker compose down
```

Don't add `-v` to that command on a site whose content you want to keep: it deletes
the `data` and `keys` volumes, and with them the content and the accounts.

To run a tested version, check out the newest release instead of `main` (which can
change at any time). Releases are listed on the repository's Releases page:

```sh
git checkout "$(git describe --tags --abbrev=0)"
```

## Documentation

The pages below are also published as a website:
https://markdwashburn.github.io/neighborhood-website/

| To | Read |
| --- | --- |
| Sign in and change what the site says | [Edit the site](docs/edit-the-site.md) |
| Use your own content, add admins, back up, read the logs | [Run the site](docs/run-the-site.md) |
| Write a content folder | [Content format](docs/content-format.md) |
| Know exactly what the site and the editor do | [Behavior](docs/behavior.md) |
| See what's protected, and what isn't | [Security](docs/security.md) |
| Use the site with a keyboard, a screen reader or a phone | [Accessibility](docs/accessibility.md) |
| Run the tests and scans | [Run the tests](docs/run-the-tests.md) |
| Host the code on GitHub | [Set up a GitHub repository](docs/github.md) |

## Run the tests

The tests run in containers with no internet access, after one step that downloads
the test tools. The commands, and what each test covers, are in
[Run the tests](docs/run-the-tests.md).

## Contributing

See `CONTRIBUTING.md`. Changes are listed in `CHANGELOG.md`. To report a security
problem, see `SECURITY.md`.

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
