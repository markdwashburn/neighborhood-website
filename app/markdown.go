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
	"github.com/yuin/goldmark/text"
)

// markdown reads and writes plain CommonMark with the library's safe defaults:
// no extensions, no raw HTML.
var markdown = goldmark.New()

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
}

// parseMarkdown reads Markdown text and checks that it uses only the allowed
// formatting: paragraphs, bold, italic, lists, links to https:// and mailto:
// addresses, and subheadings written with "##". It reports every problem once.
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
	// The library escaped the editor's text and wrote only the tags allowed above.
	return template.HTML(out.String()), nil //nolint:gosec // see the line above
}
