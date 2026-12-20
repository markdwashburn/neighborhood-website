# HTTP tests for the site. Run by the "http" test container.
# {{base}} is the site's address, set in tests/compose.yaml.

# The home page: correct type and every security header, with exact values.
# The first request retries while the site is still starting up.
GET {{base}}/
[Options]
retry: 10
retry-interval: 500
HTTP 200
Content-Type: text/html; charset=utf-8
Content-Security-Policy: default-src 'none'; style-src 'self'; img-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'
X-Content-Type-Options: nosniff
Referrer-Policy: strict-origin-when-cross-origin
Permissions-Policy: camera=(), geolocation=(), microphone=(), payment=(), usb=()
X-Frame-Options: DENY
Cross-Origin-Opener-Policy: same-origin
Cross-Origin-Resource-Policy: same-origin
Cache-Control: no-cache
[Asserts]
header "Server" not matches /\d/
header "X-Powered-By" not exists
body contains "<h1>"

# Browsers revalidate (Cache-Control: no-cache); an unchanged page gets a short 304.
GET {{base}}/
HTTP 200
[Captures]
etag: header "ETag"

GET {{base}}/
If-None-Match: {{etag}}
HTTP 304

# The stylesheet loads, with the security headers.
GET {{base}}/style.css
HTTP 200
[Asserts]
header "Content-Type" startsWith "text/css"
header "Content-Security-Policy" exists
header "X-Content-Type-Options" == "nosniff"

# robots.txt loads as plain text.
GET {{base}}/robots.txt
HTTP 200
Content-Type: text/plain; charset=utf-8
[Asserts]
body contains "User-agent: *"

# A missing page is a 404 with the site's own page, still with the security headers
# and no version.
GET {{base}}/does-not-exist
HTTP 404
Content-Type: text/html; charset=utf-8
[Asserts]
body contains "<h1>Page not found</h1>"
header "Content-Security-Policy" exists
header "X-Content-Type-Options" == "nosniff"
header "X-Frame-Options" == "DENY"
header "Server" not matches /\d/

# Only GET (and HEAD) is allowed: POST is refused, with the headers.
POST {{base}}/
`x`
HTTP 403
[Asserts]
header "Content-Security-Policy" exists
body contains "<h1>Request not allowed</h1>"

# Project files that aren't part of the site are never served: the app writes
# only the finished site, and .dockerignore keeps the rest out of the images.
GET {{base}}/Dockerfile
HTTP 404

GET {{base}}/content.json
HTTP 404

GET {{base}}/app/main.go
HTTP 404

GET {{base}}/templates/layout.html
HTTP 404

GET {{base}}/compose.yaml
HTTP 404

GET {{base}}/nginx/default.conf
HTTP 404

GET {{base}}/tests/site.hurl
HTTP 404

GET {{base}}/.git/config
HTTP 404

# The photo loads as a JPEG, with the security headers.
GET {{base}}/images/hero.jpg
HTTP 200
Content-Type: image/jpeg
[Asserts]
header "X-Content-Type-Options" == "nosniff"
header "Content-Security-Policy" exists

# The site icon loads as SVG, with the security headers.
GET {{base}}/favicon.svg
HTTP 200
Content-Type: image/svg+xml
[Asserts]
header "Content-Security-Policy" exists

# The iOS home-screen icon loads as PNG, with the security headers.
GET {{base}}/apple-touch-icon.png
HTTP 200
Content-Type: image/png
[Asserts]
header "Content-Security-Policy" exists

# HEAD works like GET, without a body.
HEAD {{base}}/
HTTP 200
[Asserts]
header "Content-Security-Policy" exists

# Other methods are refused (TRACE is refused by nginx itself).
PUT {{base}}/
HTTP 403

DELETE {{base}}/
HTTP 403

OPTIONS {{base}}/
HTTP 403

PATCH {{base}}/
HTTP 403

TRACE {{base}}/
HTTP 405

# Request bodies over 1 KB are refused, with the security headers.
POST {{base}}/
file,large-body.txt;
HTTP 413
[Asserts]
header "Content-Security-Policy" exists

# Folders are never listed.
GET {{base}}/images/
HTTP 403
[Asserts]
body not contains "Index of"

# The calendar feed is served as a calendar, with the security headers and the
# Windows-style line endings (CRLF) that the iCalendar standard requires.
GET {{base}}/calendar.ics
HTTP 200
[Asserts]
header "Content-Type" == "text/calendar; charset=utf-8"
header "Content-Security-Policy" exists
body startsWith "BEGIN:VCALENDAR\r\nVERSION:2.0\r\n"
