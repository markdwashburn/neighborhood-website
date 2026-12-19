# Security

What the site protects and how, and what it doesn't. For the exact rules a visitor
or an editor meets (waits, limits, messages), see [Behavior](behavior.md).

To report a security problem, see the project's [security policy](https://github.com/markdwashburn/neighborhood-website/blob/main/SECURITY.md).

## The containers and the pages

Both containers run as non-root users with read-only file systems, no Linux
capabilities, and memory and process limits. The app, which builds the pages and
runs the editor, can be reached only by the web server and has no way out to the
internet; it runs on a minimal image with no shell, and reads the content folder
read-only. It checks all the content before building anything (sizes, formats, and
links that must use `https://`), and escapes text so that content can't add HTML or
scripts to the pages. Only it can write the finished pages; the web server reads
them read-only.

Only the app can read the database and its backups' working
copies (the web server has no access to them). Content is passed to the database as
data, never as part of a command, and is checked again each time it's read back. A
backup is checked before it replaces anything.

The Go libraries the program uses are pinned to exact versions with checksums
(`app/go.mod` and `app/go.sum`); the build downloads them in one step, refuses any
that don't match, and then compiles with no network access.

The web server allows only GET and HEAD requests to the public site, hides its
version, and sends security headers (including a Content Security Policy) on every
response.

## The editor

- **Signing in** needs a password and an authenticator code. Passwords are stored as
  Argon2id hashes; authenticator secrets are encrypted with a key kept outside the
  database; recovery codes, session tokens and sign-up links are stored only as
  hashes. A code works once.
- **Guessing** is slowed down per account (growing waits of up to 15 minutes, never a
  permanent lockout) and limited per address by the web server. The waits apply to
  the right password too. A browser the person has signed in from before keeps its
  own count (a device cookie), so someone who knows an editor's email address and
  fails on purpose delays only sign-ins from browsers that editor hasn't used. A
  failed sign-in gets the same answer whatever was wrong, so it doesn't show which
  accounts exist.
- **Changing accounts** (inviting, roles, deactivating accounts, passwords, recovery
  codes) needs the password and an authenticator code again unless the person signed
  in or confirmed in the last 10 minutes, so a session left open can't do it. Only admins reach other
  people's accounts, and no admin can change their own there.
- **Sign-up links** are shown once to the admin who made them and aren't emailed.
  Whoever has a link can set up that account, within the hour it works.
- **Sessions** use a cookie that scripts can't read and that browsers send only to
  the editor, over a secure connection, and never with requests that another website
  started. Forms submitted from another website are refused.
- **Its pages** are never cached, carry their own strict Content Security Policy, and
  are answered only under the editor's own name.
- **A record** is kept in the database of sign-ins, sign-outs, sign-up links, every
  change to the content (drafts saved, published, discarded, unpublished, with who
  did it) and requests refused for lack of permission, without passwords, codes or tokens. The web
  server's logs leave out the secret part of sign-up links.
- **Text people write** goes through the same checks as a content folder. Formatted
  text is read with HTML turned off, and anything outside the allowed formatting
  refuses the save, so an editor can't add HTML or scripts to the site.
- **Each page and each action** checks the session and the person's permission
  again. Publishing and taking an item off the site need their own permission.

## What isn't protected

- Someone who tricks a person into typing their password and a fresh code into a
  fake sign-in page.
- Behind a proxy, the sign-in limit per address is shared by all visitors: see
  [Run the site](run-the-site.md#give-the-site-its-own-address).

## Known-vulnerability scan

The scan that looks for known security problems in the images and the code is
described in [Run the tests](run-the-tests.md#scan-for-known-vulnerabilities).
