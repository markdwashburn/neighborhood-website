# HTTP tests for the editor, reached through the web server under its own name.
# Run by the "http" test container. {{editor}} is the editor's address and {{base}}
# the public site's, both set in tests/compose.yaml. Signing in for real needs an
# authenticator code, which these tests can't make: the Go tests cover that
# (app/server_test.go). Here: the wiring between the web server and the editor.

# The sign-in page, with the editor's own security headers. Retries while the
# editor is still starting up.
GET {{editor}}/login
[Options]
retry: 10
retry-interval: 500
HTTP 200
Content-Type: text/html; charset=utf-8
Content-Security-Policy: default-src 'none'; style-src 'self'; img-src 'self' data:; form-action 'self'; base-uri 'none'; frame-ancestors 'none'
X-Content-Type-Options: nosniff
Referrer-Policy: no-referrer
Permissions-Policy: camera=(), geolocation=(), microphone=(), payment=(), usb=()
X-Frame-Options: DENY
Cross-Origin-Opener-Policy: same-origin
Cross-Origin-Resource-Policy: same-origin
Cache-Control: no-store
[Asserts]
header "Server" not matches /\d/
header "X-Powered-By" not exists
header "Set-Cookie" not exists
body contains "<h1>Sign in</h1>"
body contains "autocomplete=\"current-password\""

# Its stylesheets load.
GET {{editor}}/static/style.css
HTTP 200
[Asserts]
header "Content-Type" startsWith "text/css"

GET {{editor}}/static/editor.css
HTTP 200
[Asserts]
header "Content-Type" startsWith "text/css"

# Nobody is signed in: the start page sends the browser to the sign-in page.
GET {{editor}}/
HTTP 303
Location: /login

# A sign-in that's wrong gets the general answer and no cookie.
POST {{editor}}/login
Sec-Fetch-Site: same-origin
[FormParams]
email: nobody@example.org
password: not a real password
code: 000000
HTTP 401
[Asserts]
header "Set-Cookie" not exists
body contains "role=\"alert\""

# A form on another website can't submit to the editor.
POST {{editor}}/login
Origin: http://attacker.example
[FormParams]
email: nobody@example.org
password: not a real password
code: 000000
HTTP 403

# The content pages send a visitor who isn't signed in to the sign-in page, and
# show them nothing.
GET {{editor}}/items/1
HTTP 303
Location: /login
[Asserts]
body not contains "Maple Hill"

GET {{editor}}/items/1/preview
HTTP 303
Location: /login

GET {{editor}}/items/1/history
HTTP 303
Location: /login

GET {{editor}}/new/event
HTTP 303
Location: /login

# Nor can they change anything.
POST {{editor}}/items/1
Sec-Fetch-Site: same-origin
[FormParams]
base: 1
action: publish
siteName: Changed by a stranger
HTTP 401

POST {{editor}}/new/news
Sec-Fetch-Site: same-origin
[FormParams]
action: publish
title: Posted by a stranger
date: 2026-12-10
HTTP 401

# The same goes for the People and account pages.
GET {{editor}}/people
HTTP 303
Location: /login

GET {{editor}}/account
HTTP 303
Location: /login

GET {{editor}}/account/password
HTTP 303
Location: /login

POST {{editor}}/people/new
Sec-Fetch-Site: same-origin
[FormParams]
name: Invited by a stranger
email: stranger@example.org
role: admin
HTTP 401

POST {{editor}}/account/codes
Sec-Fetch-Site: same-origin
HTTP 401

# A form larger than the editor accepts is turned away by the web server.
POST {{editor}}/login
Sec-Fetch-Site: same-origin
Content-Type: application/x-www-form-urlencoded
file,oversized-form.txt;
HTTP 413

# A made-up sign-up link.
GET {{editor}}/enroll/not-a-real-link
HTTP 404

# The health check is for Docker only.
GET {{editor}}/health
HTTP 404

# The editor's pages aren't reachable under the public site's name.
GET {{base}}/login
HTTP 404

GET {{base}}/static/editor.css
HTTP 404

# Many sign-in tries from one address: the web server starts refusing them. Each
# uses another email address, so it's the per-address limit that's reached, not the
# editor's own per-account slow-down.
POST {{editor}}/login
Sec-Fetch-Site: same-origin
[FormParams]
email: one@example.org
password: x
code: 000000
HTTP *

POST {{editor}}/login
Sec-Fetch-Site: same-origin
[FormParams]
email: two@example.org
password: x
code: 000000
HTTP *

POST {{editor}}/login
Sec-Fetch-Site: same-origin
[FormParams]
email: three@example.org
password: x
code: 000000
HTTP *

POST {{editor}}/login
Sec-Fetch-Site: same-origin
[FormParams]
email: four@example.org
password: x
code: 000000
HTTP *

POST {{editor}}/login
Sec-Fetch-Site: same-origin
[FormParams]
email: five@example.org
password: x
code: 000000
HTTP *

POST {{editor}}/login
Sec-Fetch-Site: same-origin
[FormParams]
email: six@example.org
password: x
code: 000000
HTTP 429

# The "confirm it's you" page shares that limit.
GET {{editor}}/confirm
HTTP 429
