# Behavior

What the site and the editor do, feature by feature. Each feature has the same three
parts: what it does, its rules, and what it refuses. This page describes
only what is built and tested; a change to the app's behavior changes this page in
the same pull request.

For steps, see [Edit the site](edit-the-site.md) and [Run the site](run-the-site.md).
For why the protections are what they are, see [Security](security.md).

## The public site

**What it does:** One home page with the site's name and tagline, the introduction, a photo, upcoming
events, news and social media links, plus a calendar feed at `/calendar.ics`.

**Rules:**

- A section without content is left out, with no empty heading.
- The page shows the next 10 events, soonest first. An event that had ended when
  the pages were last written isn't shown. An event in another year shows its year.
- The pages aren't rewritten as time passes, only when the site starts or something
  is published, so an event that ends stays on the page until then.
- The page shows the 10 newest news items, newest first.
- The calendar feed has every event, and exists only when there are events.
- The pages are files. Each file is replaced in one step, so a visitor gets the old
  file or the new one, never half of one.

**Refused:**

Any request to the public site other than reading a page (GET or HEAD).

## Accounts and sign-in

**What it does:** People sign in to the editor with an email address, a password and a six-digit code
from an authenticator app, or a recovery code in place of that code.

**Rules:**

- Nobody can sign up by themselves. An admin is added from the command line, which
  prints a sign-up link.
- A sign-up link works once, for one hour. Making a new one cancels the old one.
- A password has 12 to 128 characters.
- Setting up gives ten recovery codes, shown once. Each works once.
- An authenticator code works once.
- Every signed-in person can edit and publish.

**Refused:**

- A wrong email address, password or code: "That email address, password or code
  isn't right." The answer is the same whichever was wrong.
- Repeated failures for one account: growing waits of up to 15 minutes, with "Too
  many tries. Wait a few minutes, then try again." The wait applies to the right
  password too. An account is never locked for good.
- More than 10 requests a minute to the sign-in and sign-up pages from one address
  (after a first 5): the web server answers 429 Too Many Requests.
- Failures stop counting after 24 hours. The first 3 failures carry no wait.
- A used, expired or unknown sign-up link: "This link doesn't work".

## Sessions

**What it does:** Signing in starts a session, kept in a cookie, so that each page doesn't ask for the
password again.

**Rules:**

- A session ends after 2 hours without use.
- A session ends 8 hours after signing in, however much it's used.
- Signing out ends it at once. **Sign out on every device** ends all of the
  person's sessions, and so does starting their sign-in over.
- The browser forgets the cookie when it's closed.
- The browser sends the cookie only on requests that start from the editor itself.
  Arriving at the editor from a link on another site shows the sign-in page, even
  with a session; opening the editor's address directly shows it signed in.

**Refused:**

- A page opened without a session: the browser is sent to the sign-in page.
- A form sent without a session: "You're signed out." If the form held text, the
  page shows that text so it can be copied, and saves nothing.
- A form sent from another website.

## Items, drafts and versions

**What it does:** The site's content is a set of items: one for the general text (name, organization
name, tagline, description, introduction, social media links), one for each event
(title, start, end, location) and one for each news item (title, date, text). Each
item can have a published version, which the site shows, and a draft, which only the
editor shows.

**Rules:**

- **Save draft** stores the fields as a new version and makes it the draft. The site
  doesn't change.
- Every save that stores fields adds a version. A version is never changed or
  removed.
- The item's page shows a preview: the introduction or the news text as formatted,
  or an event's date and time line.
- **Discard this draft** drops the draft. An item that isn't on the site (never
  published, or taken off it) is then gone from the editor; its versions stay in the
  database.
- A new news item starts with today's date in the site's time zone.
- The photo, the site's address and the time zone aren't in any form, and are kept
  as they are.

**Refused:**

- A field that fails its checks: nothing is saved. The page says "Some fields need
  fixing. Nothing was saved.", lists each problem with a link to its field, and marks
  the fields. What was typed stays in the form.
- A save from a page loaded before someone else's change: "Someone else changed this
  while you were editing, so nothing was saved." What was typed stays in the form,
  and saving that page again is refused again.
- An event, when the site has no time zone set.

## Publishing

**What it does:** **Save and publish** saves the fields and makes that version the one the site shows.
**Take off the site** removes an event or a news item from the site and keeps it as
a draft.

**Rules:**

- Publishing rewrites the site's pages right away.
- Before anything is published or taken down, the whole site is checked and built
  with the change in it. If that fails, the site doesn't change.
- **Save and publish** with nothing changed publishes the existing draft. With no
  draft either, it answers "Nothing was changed, so there was nothing to publish."
  and writes the site's pages again.
- The general text can't be taken off the site.
- Importing a content folder replaces everything on the site and drops every draft.
  The versions stay. The pages change when they're next built.

**Refused:**

- A change the whole site can't take, such as a second event with the same title and
  start: "Saved as a draft, but not published: the site wouldn't be right with this
  change."
- If the pages can't be written after a change is saved: "Saved, but the site wasn't
  updated". The site keeps showing its earlier pages until a publish succeeds.

## History

**What it does:** An item's history lists every saved version, newest first, with when it was saved
and by whom, and marks the one on the site and the current draft.

**Rules:**

- A version from a content folder is marked "from a content folder".
- **Copy this version into the draft** saves that version's fields as a new version
  and makes it the draft. The site doesn't change until that draft is published.
- Only the fields a form can change are copied.

**Refused:**

- Copying a version when someone else has changed the item since the history page
  was loaded.
- A version that no longer passes the checks: the item's form opens with its fields
  and the problems, and nothing is saved.

## Formatted text

**What it does:** The introduction and a news item's text are written in Markdown and shown formatted.
Every other field is plain text.

**Rules:**

Allowed:

- Paragraphs, separated by an empty line.
- `**bold**` and `*italic*`.
- Bulleted lists (lines that start with "- ") and numbered lists ("1. ").
- Links written as `[text](https://example.org)`, to `https://` and `mailto:`
  addresses only, with text between the brackets.
- One level of subheading: lines that start with "## ".
- Simple tables: a header row such as `| Day | Place |`, then a line such as
  `|---|---|`, then one row for each line of the table. Cells can hold bold, italic
  and links. Write `\|` for a `|` inside a cell, and leave an empty line after the
  table.

A subheading in the introduction is shown one level under the page's title, and one
in a news item one level under the item's title.

A table wider than the screen scrolls sideways inside its own box; the page doesn't.
A column's alignment (colons in the `|---|` line) is ignored: every cell is aligned
left.

**Refused:**

Anything else, with a message that names the field and says what isn't supported:
HTML ("HTML isn't supported"), images, code, quotes, divider lines and other heading
levels, and links to other kinds of address ("links must start with https:// or
mailto:").

In a table cell, the same things are refused as anywhere else. A table row with more
cells than the table's first row is refused too ("a table row has more cells than
the table's first row"), since the extra cells wouldn't be shown.

## Limits

**What it does:** Every text and list has a size limit, checked the same way for a content folder and
for the editor.

**Rules:**

| What | Limit |
| --- | --- |
| Names and titles | 150 characters |
| The description and the photo's caption | 2,000 characters |
| The introduction and each news item's text | 10,000 characters |
| Events, and news items | 100 of each |
| The photo | 2 MB |
| A form sent to the editor | 128 KB |

- Links in plain fields must be complete addresses starting with `https://`.
- An event's end must be after its start.
- Two events can't have the same title and start.

**Refused:**

A text over its limit ("longer than 150 characters", for example), a text with
control characters such as tabs, a text that starts or ends with spaces (in a
content folder; the editor trims them), and a form over 128 KB.

## The record

**What it does:** The database keeps a record of what happens in the editor.

**Rules:**

- It records sign-ins (and when a recovery code was used), sign-outs, sign-up links
  made and used, sign-ins started over, each draft saved, publish, take-down and
  discard with who did it, and any request refused because the person's role doesn't
  allow it.
- Failed sign-ins are in the editor's log, not in this record.
- It never holds passwords, codes, tokens or the text people wrote.
