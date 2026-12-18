package main

// Markdown: the light formatting editors may use in longer texts (the site's
// introduction, a news item's text). Only a short list of formatting is allowed,
// to keep pages consistent and readable; anything else is refused with a message
// that says what, instead of being dropped without a word.
//
// Text is stored as the editor typed it and turned into HTML when the pages are
// built. The Markdown library never passes HTML through and never writes a link
// it considers dangerous; the list here is stricter still.

import (
	"bytes"
	"errors"
	"fmt"
	"html/template"
	"slices"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

// markdown reads and writes plain CommonMark with the library's safe defaults (no
// raw HTML), plus one extension: tables. A column's alignment (":---:") is
// ignored: the library would write it as a style on each cell, which the site's
// Content Security Policy doesn't allow.
var markdown = goldmark.New(goldmark.WithExtensions(
	extension.NewTable(extension.WithTableCellAlignMethod(extension.TableCellAlignNone)),
))

// What refused formatting is called in the message to the editor.
var refusedMarkdown = map[ast.NodeKind]string{
	ast.KindBlockquote:      "quotes (lines that start with >) aren't supported",
	ast.KindCodeBlock:       "code blocks aren't supported (don't start a line with four or more spaces)",
	ast.KindFencedCodeBlock: "code blocks (```) aren't supported",
	ast.KindCodeSpan:        "code formatting (`backticks`) isn't supported",
	ast.KindHTMLBlock:       "HTML isn't supported",
	ast.KindRawHTML:         "HTML isn't supported",
	ast.KindImage:           "images aren't supported yet",
	ast.KindThematicBreak:   "divider lines (---) aren't supported",
}

// Formatting that is allowed as it is. Headings and links are allowed with
// conditions, checked in parseMarkdown.
var allowedMarkdown = map[ast.NodeKind]bool{
	ast.KindDocument: true, ast.KindParagraph: true, ast.KindTextBlock: true,
	ast.KindText: true, ast.KindString: true, ast.KindEmphasis: true,
	ast.KindList: true, ast.KindListItem: true,
	east.KindTable: true, east.KindTableHeader: true, east.KindTableRow: true, east.KindTableCell: true,
}

// parseMarkdown reads Markdown text and checks that it uses only the allowed
// formatting: paragraphs, bold, italic, lists, tables, links to https:// and
// mailto: addresses, and subheadings written with "##". It reports every problem
// once.
func parseMarkdown(src []byte) (ast.Node, error) {
	doc := markdown.Parser().Parse(text.NewReader(src))
	var problems []string
	note := func(problem string) {
		if !slices.Contains(problems, problem) {
			problems = append(problems, problem)
		}
	}
	err := ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.Heading:
			if n.Level != 2 {
				note(`subheadings must start with "## " (other heading levels aren't supported)`)
			}
		case *ast.Link:
			if !allowedLink(string(n.Destination)) {
				note("links must start with https:// or mailto:")
			}
			if !n.HasChildren() {
				note("a link needs text between the [ and ]")
			}
		case *ast.AutoLink:
			if n.AutoLinkType == ast.AutoLinkURL && !allowedLink(string(n.URL(src))) {
				note("links must start with https:// or mailto:")
			}
		case *east.TableRow:
			if rowDropsText(n, src) {
				note(`a table row has more cells than the table's first row (write \| for a | inside a cell)`)
			}
		default:
			if problem, refused := refusedMarkdown[n.Kind()]; refused {
				note(problem)
				return ast.WalkSkipChildren, nil
			}
			if !allowedMarkdown[n.Kind()] {
				note("formatting that isn't supported (" + n.Kind().String() + ")")
				return ast.WalkSkipChildren, nil
			}
		}
		return ast.WalkContinue, nil
	})
	if err != nil {
		return nil, err
	}
	if len(problems) > 0 {
		return nil, errors.New(strings.Join(problems, "; "))
	}
	return doc, nil
}

// rowDropsText reports whether a table row was typed with more cells than the
// table has columns. The library keeps only as many cells as there are columns and
// drops the rest without a word, so the check looks at the typed line: after the
// last cell that was kept, there should be nothing but the closing "|".
func rowDropsText(row *east.TableRow, src []byte) bool {
	last := row.LastChild()
	if last == nil || last.Lines().Len() == 0 {
		return false // a row with fewer cells than columns: nothing was dropped
	}
	rest := src[last.Lines().At(0).Stop:]
	if end := bytes.IndexByte(rest, '\n'); end >= 0 {
		rest = rest[:end]
	}
	rest = bytes.TrimSpace(rest)
	return len(rest) > 0 && !bytes.Equal(rest, []byte("|"))
}

// allowedLink reports whether a link in Markdown text may go there: a complete
// https address or an email address. Nothing else: no http:, no javascript:, no
// addresses relative to the page.
func allowedLink(dest string) bool {
	return (strings.HasPrefix(dest, "https://") && len(dest) > len("https://")) ||
		(strings.HasPrefix(dest, "mailto:") && strings.Contains(dest, "@"))
}

// markdownHTML turns checked Markdown text into HTML. Subheadings are written at
// headingLevel (2 for <h2>), whichever level is right for where the text appears
// on the page, so the page's outline stays correct for screen readers.
func markdownHTML(src string, headingLevel int) (template.HTML, error) {
	if src == "" {
		return "", nil
	}
	source := []byte(src)
	doc, err := parseMarkdown(source)
	if err != nil {
		return "", err
	}
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if h, ok := n.(*ast.Heading); ok && entering {
			h.Level = headingLevel
		}
		return ast.WalkContinue, nil
	})
	var out bytes.Buffer
	if err := markdown.Renderer().Render(&out, source, doc); err != nil {
		return "", fmt.Errorf("markdown: %w", err)
	}
	// The library escaped the editor's text and wrote only the tags allowed above,
	// so "<table>" in its output is always a table's own tag, never typed text.
	html := tableBox.Replace(out.String())
	return template.HTML(html), nil //nolint:gosec // see the comment above
}

// tableBox puts each table in a box that scrolls sideways when the table is
// wider than the screen, instead of stretching the page. The box can take the
// keyboard's focus, so that it can be scrolled without a mouse, and has a name for
// screen readers to announce when it does. Every table's box is a stop for the Tab
// key, even when the table fits: knowing whether it fits would take a script.
var tableBox = strings.NewReplacer(
	"<table>", `<div class="table-scroll" role="group" aria-label="Table, scrolls sideways" tabindex="0"><table>`,
	"</table>", "</table></div>",
)
