# Changelog

All notable changes to this project are documented in this file. The format is based on
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project follows
[Semantic Versioning](https://semver.org/spec/v2.0.0.html). Versions before 1.0.0 are
early development: anything may change between them.

## [Unreleased]

### Added

- The site's content is kept in a database (SQLite, in the new `data` volume), with
  each item's earlier versions kept as history. This prepares for editing the content
  in the browser.
- An editor at its own address (`edit.` in front of the site's name), where people
  sign in with a password and an authenticator app. Admins are added with the new
  `create-admin` command, which prints a one-time sign-up link. Sessions end after
  2 hours without use, and 8 hours after signing in.
- Editing in the editor: the site's details, events and news, with drafts, a
  preview page that a saved draft is published from, unpublishing, and a history of
  every version that earlier versions can be restored from. Formatted text, tables
  included, is shown in the preview and the history as the site shows it.
- A People page for admins: invite someone (the page shows a one-time sign-up link
  to send them), make a new link, reset someone's sign-in, change a role, and
  deactivate or reactivate an account.
- Everyone can change their own password and get new recovery codes.
- Changing accounts, passwords or recovery codes asks for the password and an
  authenticator code again when the last check is more than 10 minutes old.
- A browser you've signed in from keeps its own count of failed sign-ins, so someone
  failing on purpose with your email address no longer makes you wait there.
- A clearer editor: the same links at the top of every page (Site content, People,
  Your account, Sign out) with the current one marked, a way back above each page's
  heading, a Your account page, a table of people, and a status tag on every item
  and person.
- Light formatting (Markdown) in the introduction and in news text: paragraphs, bold,
  italic, lists, links, subheadings and simple tables. Anything else is refused with
  a message.
- New commands: `import` and `export` (the content, as a content folder), `backup`
  and `restore` (the database and images), and `check`. The docs have the command
  lines. A restore needs the editor stopped first, and refuses to run otherwise.

### Changed

- The editor's addresses say "sign in": `/sign-in`, `/sign-out` and
  `/sign-out-everywhere` replace `/login`, `/logout` and `/logout-everywhere`.
- Recovery codes are longer: four groups of four characters, in place of two
  groups of five.
- The database starts from one schema file. A database made by an earlier
  unreleased build can't be opened: start with an empty data volume.
- A news item's text is `text` in `content.json`, in place of `summary`.
- The editor's "General text" is now "Site details".
- The links form shows only the rows in use, with "Add a link" or "Add another link" to
  unfold one more, up to 6 links (the limit was 20). Sending the form closes gaps
  between rows.
- When the web server refuses an editor request, or can't reach the editor, it
  shows a page in the editor's style that says what to do, with the security
  headers, in place of its built-in error page. These pages answer only at the
  editor's address.
- Signing in from a browser that's already signed in ends the earlier session.
- A command refuses a flag it doesn't use, such as `backup -email`, instead of
  ignoring it.
- The calendar feed is served as `text/calendar; charset=utf-8`.
- The editor has a "Skip to content" link, like the public site.
- News dates are set by publishing: a news item gets its date when it goes on the
  site, and "Updated" with the date of any later publish. Unpublishing it and
  publishing it again dates it as new. The editor's news form no longer has a date
  field.
- In the calendar feed, an event keeps its ID when its title or time changes, and
  each entry says when it last changed and how many times. The feed says which
  site it belongs to, and event IDs no longer contain the site's address. Calendar apps that
  subscribed before this change see each event as new once.
- The bottom of each page can link to any sites, in place of the
  fixed Facebook and Instagram links. The editor suggests each link's text from its
  address.
- The content format is now version 3: in `content.json`, set `schemaVersion` to `3`,
  write `intro` as one text (an empty line between paragraphs) instead of a list,
  and replace `social` with `links`, a list of `url` and `text` pairs. A news item
  has `published` in place of `date`, and may have `updated`; both are moments in
  UTC, such as `2026-12-10T15:04:05Z`. Events may have `id`, `sequence`,
  `published` and `updated`.
  The introduction and news text are now read as formatted text, so text that was
  fine before can be refused (HTML tags, lines starting with `>` or `#`, backticks)
  or look different (`*word*` becomes italic). If the site doesn't start after the
  upgrade, `docker compose logs app` names the text: fix it in the content folder
  and run `import`.
- Text limits: the introduction and each news text may now have up to 10,000
  characters.
- The content folder is read only the first time the site starts. After that, a
  changed content folder takes effect only when you run `import`.
- `docker compose down -v` now deletes the site's content, not only the built pages.
- Checking a content folder is now the `check` command in place of the `-check` flag.
- Building the page builder's image downloads Go libraries (checked against
  `app/go.sum`); it used to need no downloads beyond the base images.
- The `render` service is now `app` and stays running, as the editor. Commands are
  given to `app` (`docker compose run --rm app backup`), and building the pages again
  is `docker compose run --rm app render`.
- A new `keys` volume holds the editor's encryption key. `docker compose down -v`
  deletes it too.
- The documentation moved from README.md to pages in `docs/`: how to edit the site, run
  it and test it, the content format, what the site and editor do, and security.
  README.md links to each. A new page,
  [Accessibility](docs/accessibility.md), says how the site works with a keyboard,
  a screen reader, a phone and dark mode.
  The pages are also published as a website with GitHub Pages, and
  [Set up a GitHub repository](docs/github.md) gained steps for that and for code
  scanning.
- The license is now the PolyForm Noncommercial License 1.0.0: commercial use isn't
  allowed, and shared copies must include the license and a credit to this project.

## [0.3.0] - 2026-12-17

### Added

- The home page is built from a content folder (`content/content.json` and a photo)
  each time the site starts, by a new page builder written in Go. Set `CONTENT_DIR` to
  use your own content; README.md lists its fields.
- The content is checked before anything is built: if it has a problem, the log lists
  what's wrong and a running site keeps its earlier pages. Two events with the same
  title and start are refused, since calendar apps would show only one. Photos may have
  uppercase extensions, as phones name them (`IMG_1234.JPG`).
- Sections without content (photo, events, news, social links) are left out, and
  dates of events outside the current year show the year.
- The site's own "Page not found" and "Request not allowed" pages.
- Tests for the Go code (formatting, go vet, unit tests and golangci-lint) and a second
  test site with only the required content. CI also checks the Go code with
  govulncheck and scans the page builder's image.

### Changed

- CI reuses the built accessibility test image between runs instead of rebuilding it.
- Browsers check with the server before reusing a saved page (`Cache-Control:
  no-cache`), so content changes show right away.
- The home page photo comes in one size, 1024 pixels wide.

### Removed

- The hand-written pages in `site/`: the sample content is now in `content/`.

## [0.2.0] - 2026-12-17

### Added

- A Dockerfile check (Hadolint) in the tests.
- An issue form link that sends security reports to private reporting.

### Changed

- The accessibility test image runs on Debian 13.
- Text files are stored with Unix line endings.

### Fixed

- A merge right after another no longer cancels the first one's release.

### Security

- The setup guide requires signed commits on `main`.
- The setup guide allows only the actions the workflow uses, requires them pinned, and
  requires both CI checks.
- The release job refuses a version tag that was pushed by hand.
- CI no longer publishes a build-record file with each run.

## [0.1.0] - 2026-12-17

### Added

- A home page with placeholder content (introduction, events, news), a sample calendar
  feed (`/calendar.ics`), site icons and `robots.txt`, in light and dark mode.
- nginx in a hardened container: non-root, read-only, no Linux capabilities, memory and
  process limits, GET and HEAD only, security headers, and logs that protect privacy.
- Offline tests in containers: HTML, CSS and SVG, links, HTTP responses, accessibility,
  and the GitHub workflows.
- CI on GitHub: the tests and a known-vulnerability scan on every pull request and every
  week, plus Dependabot updates.
- A security policy, a contributing guide, a pull request template and a GitHub setup guide.
- Automatic releases: merging a new version heading in `CHANGELOG.md` tags it and
  publishes a GitHub release.

[unreleased]: https://github.com/markdwashburn/neighborhood-website/compare/v0.3.0...HEAD
[0.3.0]: https://github.com/markdwashburn/neighborhood-website/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/markdwashburn/neighborhood-website/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/markdwashburn/neighborhood-website/releases/tag/v0.1.0
