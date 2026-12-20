# Behavior

What the site and the editor do, feature by feature. Each feature has the same three
parts: what it does, its rules, and what it refuses. This page describes
only what is built and tested; a change to the app's behavior changes this page in
the same pull request.

For steps, see [Edit the site](edit-the-site.md) and [Run the site](run-the-site.md).
For why the protections are what they are, see [Security](security.md).

## The public site

**What it does:** One home page with the site's name and tagline, the introduction, a photo, upcoming
events, news and links to other sites, plus a calendar feed at `/calendar.ics`.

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

- Nobody can sign up by themselves. An admin invites people on the editor's People
  page; the first admin is added from the command line. Either way gives a sign-up
  link, which isn't emailed.
- A sign-up link works once, for one hour. Making a new one cancels the old one.
- A password has 12 to 128 characters.
- Setting up gives ten recovery codes, shown once. Each works once.
- An authenticator code works once.
- Every signed-in person can edit and publish. See
  [People and roles](#people-and-roles) for what admins can do besides.
- Each sign-in gives the browser a second cookie, kept for a year, that marks it as
  one the person has used. It lets nobody in.

**Refused:**

- A wrong email address, password or code: "That email address, password or code
  isn't right." The answer is the same whichever was wrong.
- Repeated failures for one account: growing waits of up to 15 minutes, with "Too
  many attempts. Wait a few minutes, then try again." The wait applies to the right
  password too. An account is never locked for good.
- Failures are counted separately for each browser the person has signed in from
  before, and together for all other browsers. A stranger's failures make only those
  other browsers wait.
- More than 10 requests a minute to the sign-in, confirm and sign-up pages from one address
  (after a first 5): the web server answers 429 Too Many Requests, with a page that
  says to wait a few minutes.
- While the editor is restarting or can't be reached, the web server shows a page
  that says so. Both pages are written with the site, so they don't need the editor.
- Signing in from a browser that's already signed in ends the earlier session.
- Failures stop counting after 24 hours. The first 3 failures carry no wait.
- A used, expired or unknown sign-up link: "This link doesn't work".

## People and roles

**What it does:** Admins see everyone with an account on the People page, invite
people, and change their accounts.

**Rules:**

- There are two roles. An editor edits and publishes. An admin can also use the
  People page.
- Inviting takes a name, an email address and a role, and shows a sign-up link once.
  Nothing is emailed: the admin sends the link.
- For someone who hasn't set up their sign-in, an admin can make a new link.
- Resetting a person's sign-in removes their password, authenticator and recovery
  codes, signs them out everywhere, forgets their browsers and shows a new link.
- A role change applies from the person's next page.
- Deactivating an account signs the person out everywhere and cancels their sign-up
  link. Their password and authenticator are kept, and what they wrote keeps their
  name. Reactivating it lets them sign in as before.
- Accounts are never deleted.

**Refused:**

- Any People page for someone who isn't an admin: "Your account isn't allowed to do
  that."
- An admin changing their own account on the People page, so that an admin always
  remains.
- An invitation without a name, with something that isn't an email address, or for an
  address that already has an account.
- A new link or a fresh start for an account that's deactivated.

## Your own account

**What it does:** The Your account page shows a person's name, email address and role. From it,
every signed-in person can change their password, get new recovery codes, and sign
out on every device.

**Rules:**

- A new password follows the same rules as the first, and is typed twice. Changing it
  signs the person out everywhere except in the browser they changed it in.
- New recovery codes replace the old ones, which stop working.
- These pages and the People pages ask for the password and an authenticator code
  again ("Confirm it's you") unless the person signed in or confirmed in the last
  10 minutes. A recovery code isn't accepted there.

**Refused:**

- A wrong password or code on the confirm page, with the same growing waits as at
  sign-in, counted per person.
- A form sent to one of these pages more than 10 minutes after the last check: nothing
  is changed, and the confirm page is shown.

## Sessions

**What it does:** Signing in starts a session, kept in a cookie, so that each page doesn't ask for the
password again.

**Rules:**

- A session ends after 2 hours without use.
- A session ends 8 hours after signing in, however much it's used.
- Signing out ends it at once. **Sign out on every device** ends all of the
  person's sessions, and so does resetting their sign-in.
- The browser forgets the cookie when it's closed.
- The browser sends the cookie only on requests that start from the editor itself.
  Arriving at the editor from a link on another site shows the sign-in page, even
  with a session; opening the editor's address directly shows it signed in.

**Refused:**

- A page opened without a session: the browser is sent to the sign-in page.
- A form sent without a session: "You're signed out." If the form held text, the
  page shows that text so it can be copied, and saves nothing.
- A form sent from another website.

## News dates

**What it does:** A news item's dates come from publishing it. Nobody types them.

**Rules:**

- When a news item goes on the site, the moment is recorded as its published
  time. Publishing a change later doesn't alter it.
- Every later publish, while the item is on the site, records the moment as its
  updated time.
- Unpublishing forgets both times. An item that's published again is new on the
  site: it gets that day's date and no "Updated". Its earlier versions stay in
  its history.
- The site shows only the dates, in the site's time zone (UTC if it has none), as
  "December 10, 2026 · Updated December 12, 2026". "Updated" shows even when both
  are the same day, and is never earlier than the first date. An item imported
  with a publication time still to come gets that time as its "Updated" time if
  it's published again before then.
- Saving a draft changes neither time.
- News from a content folder keeps the times in its file, and `export` writes
  them.
- The site lists news by published time, newest first.

## Calendar entries

**What it does:** Each event in the calendar feed carries what a calendar app needs to keep its copy
right when the event changes.

**Rules:**

- The feed names the site it belongs to: the calendar's name is the site's name,
  and it carries the site's address and its own address. The only line that's
  the same for every site running this app is the one that names the app.
- An event keeps one calendar ID for as long as it exists. Changing its title or
  time, or unpublishing it and publishing it again, doesn't change the ID, so a
  calendar app updates the event and doesn't add a copy.
- An ID is a random value that no other site's event has. It doesn't contain the
  site's name or address, so it stays the same if the site moves to a new
  address.
- Each entry says when the event last changed on the site, and has a sequence
  number that starts at 0 and goes up by one with every later publish. Unlike a
  news item's dates, the number doesn't start over when the event is unpublished.
- An unpublished event is left out of the feed.
- `export` writes each event's ID, sequence number and times, and `import` keeps
  them. An event in a content folder without an ID gets one made from the
  site's address and the event's title and start, so importing the same folder
  again gives the same ID. An event that's imported again under the same ID never
  gets a lower sequence number than it had.

## Links to other sites

**What it does:** The bottom of each page can have links to any other site: social media, a
newsletter, the city's pages.

**Rules:**

- The site details form shows a row for each link, with an address and a text.
  "Add a link" or "Add another link" under the last row unfolds one more empty
  row, up to 6 links. This works without JavaScript. An unfolded row can't be
  folded again, so nothing typed is ever saved from a row that's out of sight; to
  drop a link, empty its address and text.
- Sending the form moves the links up over any empty rows, so they're numbered
  from 1 without gaps; the rest keep their order. This also happens when the form
  comes back with a problem to fix.
- A row with an address and no text gets its text when it's saved: the site's name
  for well-known sites (Facebook, Instagram and others), or else the address's
  host, such as `example.org`. The text can then be changed like any other field.
- With no links, the page has no list.

**Refused:**

A row with a text and no address ("required"), and an address that isn't complete
or doesn't start with `https://`.

## Items, drafts and versions

**What it does:** The site's content is a set of items: one for the site details (name, organization
name, tagline, description, introduction, links to other sites), one for each event
(title, start, end, location) and one for each news item (title, text). Each
item can have a published version, which the site shows, and a draft, which only the
editor shows.

**Rules:**

- **Save and preview** stores the fields as a new version, makes it the draft, and
  opens the item's preview. The site doesn't change.
- Every save that stores fields adds a version. A version is never changed or
  removed.
- The preview page shows the item's saved fields for reading, with formatted text
  as the site formats it and, for an event, its date and time line. For a news
  item it shows the dates the site shows, or would show if the draft were
  published today. It has no fields to change.
- **Discard draft** drops the draft. An item that isn't on the site (never
  published, or unpublished) is then gone from the editor; its versions stay in the
  database.
- A new item's form sent twice (after the browser's Back button, say) saves to the
  item it made the first time; it doesn't add a second one.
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

**What it does:** **Publish**, on the preview page of a saved draft, makes that draft the version the
site shows.
**Unpublish** removes an event or a news item from the site and keeps it as
a draft.

**Rules:**

- Publishing rewrites the site's pages right away.
- Before anything is published or unpublished, the whole site is checked and built
  with the change in it. If that fails, the site doesn't change.
- An item is always saved as a draft and previewed before it can be published. The
  form has no publish button, and the preview has no fields, so what's published is
  what the preview showed.
- A new item that was never saved can't be published.
- If a change is published but the site's pages can't be written, the editor says
  the change is saved, and Site content shows "The site is out of date" to people
  who can publish, until the pages are written: by the next publish that works, or
  when the site is restarted.
- The site details can't be unpublished.
- Importing a content folder replaces everything on the site and drops every draft.
  The versions stay. The pages change when they're next built.

**Refused:**

- A change the whole site can't take, such as a second event with the same title and
  start: "Not published: the site wouldn't be right with this change. It's still saved as
  a draft."
- If the pages can't be written after a change is saved: "Saved, but the site wasn't
  updated". The site keeps showing its earlier pages until a later publish succeeds or the
  site is restarted.

## History

**What it does:** An item's history lists every saved version, newest first, with when it was saved
and by whom, and marks the published one and the current draft.

**Rules:**

- A version from a content folder is marked "from a content folder".
- **Restore as draft** saves that version's fields as a new version
  and makes it the draft. The site doesn't change until that draft is published.
- Only the fields a form can change are copied.

**Refused:**

- Restoring a version when someone else has changed the item since the history page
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
- The site details have up to 6 links to other sites.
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
  made and used, sign-ins reset, accounts deactivated and reactivated, role changes,
  password changes, new recovery codes, each "confirm it's you", each draft saved, publish, unpublish and
  discard with who did it, and any request refused because the person's role doesn't
  allow it.
- Failed sign-ins are in the editor's log, not in this record.
- It never holds passwords, codes, tokens or the text people wrote. A line about
  another person's account names that person by number, not by email address.
