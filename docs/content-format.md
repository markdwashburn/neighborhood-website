# Content format

A content folder holds `content.json` and, if the site has a photo, the photo in an
`images/` folder. The site reads it the first time it starts and when you import it:
see [Run the site](run-the-site.md). `content/` in the project is a complete example.

## Fields of content.json

Only `schemaVersion` and `siteName` are required.

| Field | Required | What it is |
| --- | --- | --- |
| `schemaVersion` | Yes | The content format's version: `3` |
| `siteName` | Yes | The site's name, at the top of every page |
| `organizationName` | No | The group's name, in the footer |
| `tagline` | No | A short line under the site's name |
| `description` | No | A one-sentence summary for search engines |
| `intro` | No | The introduction: one text, with light formatting |
| `siteUrl` | With events | The site's address, starting with `https://` |
| `timeZone` | With events | The neighborhood's time zone, such as `America/New_York` |
| `photo` | No | `file`, `alt` (required), `caption` and `credit` (`text`, `url`) |
| `events` | No | A list, each with `title`, `start`, and optionally `end` and `location`. `export` adds `id`, `sequence`, `published` and `updated`: see [Calendar entries](behavior.md#calendar-entries) |
| `news` | No | A list, each with `published`, `title` and optionally `text` and `updated` |
| `links` | No | Up to 6 links for the bottom of each page, each with `url` and `text` |

## Photo

A JPEG or PNG in `images/`, at most 2 MB, about 1024 pixels wide. The alt text
describes the photo for people who can't see it.

## Dates and times

Events use local time in the `timeZone`, such as `2027-01-07T19:00`. News uses
moments in UTC, such as `2026-12-10T15:04:05Z`: `published` is when the item went on
the site, and `updated`, if it's there, when it was last published again.
The site shows only their dates, in the `timeZone`. In the editor nobody
types these: see [News dates](behavior.md#news-dates) in Behavior.

## Formatted text

`intro` and a news item's `text` are written in Markdown, limited to what keeps
pages tidy and accessible. Other fields are plain text. The allowed formatting and
the text limits are the same as in the editor: see
[Formatted text](behavior.md#formatted-text) and [Limits](behavior.md#limits) in
Behavior.

## Problems in a content folder

If the content has a problem, nothing is built, and the message names the field and
says what's wrong. An example is in
[Run the site](run-the-site.md#find-out-why-the-site-didnt-start).
