# Changelog

All notable changes to this project are documented in this file. The format is based on
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project follows
[Semantic Versioning](https://semver.org/spec/v2.0.0.html). Versions before 1.0.0 are
early development: anything may change between them.

## [Unreleased]

### Changed

- CI reuses the built accessibility test image between runs instead of rebuilding it.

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

[unreleased]: https://github.com/markdwashburn/neighborhood-website/compare/v0.2.0...HEAD
[0.2.0]: https://github.com/markdwashburn/neighborhood-website/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/markdwashburn/neighborhood-website/releases/tag/v0.1.0
