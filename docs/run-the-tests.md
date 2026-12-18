# Run the tests

For contributors. The tests need only Docker with Docker Compose. They run in
containers with no internet access, after one step that downloads the test tools.

## Run all the tests

The commands below set `COMPOSE_FILE`, which tells Docker Compose to use the site's
file together with the test file. The parentheses keep that setting to these commands.

1. Download the test tools and build the site (needs the internet):

   ```sh
   (
     export COMPOSE_FILE=compose.yaml:tests/compose.yaml
     docker compose pull --ignore-buildable && docker compose build --pull
   )
   ```

1. Run the tests (offline):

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

## Remove the test containers

To remove the test containers, network and test sites afterward:

```sh
docker compose -f compose.yaml -f tests/compose.yaml down -v
```

## What the tests cover

The site-level tests run on two test sites, rendered by the tests themselves: one from
the sample content in `content/`, and one from `tests/content-minimal/`, which has
only the required content, to check that sections without content are left out
cleanly. Each test site starts with an empty database, kept in memory, and keeps
running between tests; the first line of the test commands removes the test
sites of an earlier run, so the tests always show the content folders as they are now.

| Test | What it checks | What it can't cover |
| --- | --- | --- |
| `go` | The app's Go code: formatting, common mistakes, unit tests | How the app behaves behind the web server |
| `go-lint` | The Go code against a set of linters | Whether the code does the right thing |
| `html` | The built pages' HTML, CSS and SVG | Any of the editor's pages (they aren't files) |
| `links`, `links-minimal` | Links within the two test sites | Links to other websites |
| `workflows`, `workflow-security` | The GitHub workflow and Dependabot settings, for mistakes and security problems | Whether a workflow succeeds on GitHub |
| `dockerfiles` | The Dockerfiles against best practices | Problems in the base images |
| `http` | The site's and the editor's responses: status codes, security headers, caching, request limits | Anything that needs a signed-in session |
| `a11y`, `a11y-minimal` | Accessibility of the site's pages and, in `a11y`, the editor's sign-in and message pages, in light and dark mode | The editor's signed-in pages, which need an authenticator code |

## Tests on GitHub

GitHub runs the same tests on every pull request (`.github/workflows/ci.yml`), as two
jobs at the same time to shorten the wait: `go-tests` runs `go` and `go-lint`, and
`site-tests` runs the rest. There, the built accessibility image is kept between runs
and rebuilt only when `tests/a11y/` changes.

## Scan for known vulnerabilities

The CI workflow also checks both site images, the test packages in `tests/a11y/` and
the container settings for known security problems, using Trivy, and the app's
Go code using govulncheck. Both need the internet to download their vulnerability
databases (Trivy's is about 150 MB), so they run on GitHub (on every pull request and
every Monday), not with the offline tests. `tests/.trivyignore` lists
known problems accepted for now, each with an expiry date.
