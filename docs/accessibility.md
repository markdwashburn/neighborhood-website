# Accessibility

How the site and the editor work for people who use a keyboard, a screen reader, a
phone, or dark mode. The aim is the Web Content Accessibility Guidelines (WCAG) 2.2,
level AA.

## For everyone

- **No JavaScript needed.** The pages have none, so they work with scripts turned off
  and in simple browsers.
- **Light and dark.** Colors follow your device's light or dark setting.
- **Phones.** Pages fit a narrow screen without scrolling sideways. A wide table
  scrolls inside its own box.
- **Readable text.** Text is at least 18 pixels, in lines that aren't too long, with
  colors that stand out from the background in both light and dark.

## With a keyboard

- Every link, button and field can be reached with Tab, in the order it appears on
  the page, and used with Enter or Space.
- Whatever has focus shows a clear ring around it.
- On the public site and in the editor, the first Tab stop is **Skip to content**, which jumps past the
  header.
- A table that scrolls sideways can be reached with Tab and scrolled with the arrow
  keys.
- In the editor, the confirm and change-password pages open with the cursor in the
  first field.

## Finding your way

- The header is the same on every page: the site's name links to the Site content page, and the
  link for the part you're in is marked, for the eye and for screen readers.
- In the editor, a page further in has a "Back to …" link above its heading that
  names where it goes.
- A status, such as "Published" or "Deactivated", is always written in words; its
  color is extra.

## With a screen reader

- Each page has one main heading and marked parts (header, navigation, main content,
  footer) to move between.
- The pages say what language they're in.
- The photo always has a description: content without one is refused. See
  [Content format](content-format.md#photo).
- In the editor, every field has a label, and its help text is read with it.
- When a form is refused, the reason is announced, and what you typed is kept. In the
  content forms, each wrong field is marked, and the message links to it.
- A confirmation after a change is announced too.

## What editors can and can't add

Formatted text allows only what keeps pages readable for everyone: paragraphs, bold,
italic, lists, links, subheadings and simple tables. Anything else is refused with a
message. See [Behavior](behavior.md#formatted-text).

## How we know

Automated accessibility checks run on every change, in light and dark, and new pages
are also tried by hand with a keyboard and at phone width. The automated checks are
described in [Run the tests](run-the-tests.md).

## Known limits

- The pages haven't been tried with a real screen reader yet.
- Links in the editor's lists are a little small for thumbs on a phone.

## Report a problem

Open an issue in the project's repository and say which page, and which browser or
assistive technology you used:
https://github.com/markdwashburn/neighborhood-website/issues
