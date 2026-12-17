# Contributing

Changes go through pull requests; `main` is protected.

1. For anything bigger than a small fix, open an issue first so we can agree on the approach.
2. Keep it simple: plain HTML and CSS, no framework, nothing added for a later need.
3. Run the tests before opening a pull request (README.md › Run the tests). CI runs them again.
4. Add your change under "Unreleased" in `CHANGELOG.md`.
5. Use placeholders, not real names, places, addresses or accounts.
6. Report security problems privately (see `SECURITY.md`), not in an issue.
7. To release, in a pull request: rename "Unreleased" to the new version and today's date
   (`## [0.2.0] - YYYY-MM-DD`), add an empty "Unreleased" above it, and update the links
   at the bottom of the file. Merging it tags the version and publishes the release.

By contributing, you agree that your contribution is under this project's license (0BSD,
see `LICENSE`).
