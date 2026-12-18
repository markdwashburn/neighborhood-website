# HTTP tests for the minimal test site (tests/content-minimal: only the required
# content). {{minimal}} is its address, set in tests/compose.yaml.

# The home page loads, without the sections that have no content. The first request
# retries while the site is still starting up.
GET {{minimal}}/
[Options]
retry: 10
retry-interval: 500
HTTP 200
Content-Type: text/html; charset=utf-8
[Asserts]
body contains "<h1>Maple Hill Neighborhood</h1>"
body not contains "Upcoming events"
body not contains "Recent news"
body not contains "<img"
body not contains "calendar.ics"
body not contains "Social media"

# Files for content that doesn't exist aren't written.
GET {{minimal}}/calendar.ics
HTTP 404

GET {{minimal}}/images/hero.jpg
HTTP 404

# The site's own files are still there.
GET {{minimal}}/style.css
HTTP 200
