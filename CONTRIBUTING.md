# Contributing

Changes go through pull requests; `main` is protected.

1. For anything bigger than a small fix, open an issue first so we can agree on the approach.
2. Keep it simple: plain HTML and CSS, no framework, nothing added for a later need.
3. Run the tests before opening a pull request (README.md › Run the tests). CI runs them again.
4. Add your change under "Unreleased" in `CHANGELOG.md`.
5. Use placeholders, not real names, places, addresses or accounts.
6. Report security problems privately (see `SECURITY.md`), not in an issue.
7. To release, in a pull request: rename "Unreleased" to the new version and today's date
   (`## [X.Y.Z] - YYYY-MM-DD`), add an empty "Unreleased" above it, and update the links
   at the bottom of the file. Merging it tags the version and publishes the release.
   Check what changed since the last release (`git log vX.Y.Z..main`): Dependabot
   doesn't write changelog entries, so add one for each of its updates to the site's own
   `Dockerfile` (under "Security" if it fixes a vulnerability, otherwise "Changed").
8. Before merging a Dependabot pull request that warns "Cooldown could not be applied"
   (images from ghcr.io, which doesn't publish release dates), check the release date in
   its notes and wait until the release is 14 days old.

By contributing, you agree to both of these:

- Your contribution is under this project's license (see `LICENSE`).
- You also give the project's maintainer (the owner of the
  `markdwashburn/neighborhood-website` repository on GitHub) a perpetual, worldwide,
  non-exclusive, royalty-free, irrevocable license to use, copy, change and distribute
  your contribution, and to license it to others under any terms, including commercial
  ones. You keep the copyright to your contribution.

Contribute only work that you wrote or have the right to submit on these terms.
