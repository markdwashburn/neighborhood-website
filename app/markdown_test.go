package main

import (
	"strings"
	"testing"
)

func TestMarkdownHTML(t *testing.T) {
	tests := []struct {
		name, give, want string
	}{
		{"empty", "", ""},
		{"paragraphs", "One.\n\nTwo.", "<p>One.</p>\n<p>Two.</p>\n"},
		{"bold and italic", "**Bold** and *italic*", "<p><strong>Bold</strong> and <em>italic</em></p>\n"},
		{"link", "[Sign up](https://example.org/a?b=1&c=2)", `<p><a href="https://example.org/a?b=1&amp;c=2">Sign up</a></p>` + "\n"},
		{"email link", "[Write to us](mailto:hello@example.org)", `<p><a href="mailto:hello@example.org">Write to us</a></p>` + "\n"},
		{"bare link", "<https://example.org>", `<p><a href="https://example.org">https://example.org</a></p>` + "\n"},
		{"list", "- one\n- two", "<ul>\n<li>one</li>\n<li>two</li>\n</ul>\n"},
		{"numbered list", "1. one\n2. two", "<ol>\n<li>one</li>\n<li>two</li>\n</ol>\n"},
		{"subheading at the level asked for", "## Dates", "<h3>Dates</h3>\n"},
		{"table, with alignment ignored and formatting in cells", "| Day | Where |\n|:---:|---|\n| **Mon** | [Park](https://example.org) |",
			`<div class="table-scroll" role="group" aria-label="Table, scrolls sideways" tabindex="0"><table>` + "\n<thead>\n<tr>\n<th>Day</th>\n<th>Where</th>\n</tr>\n</thead>\n" +
				"<tbody>\n<tr>\n<td><strong>Mon</strong></td>\n" + `<td><a href="https://example.org">Park</a></td>` + "\n</tr>\n</tbody>\n</table></div>\n"},
		{"table with only a header row", "| Day |\n|---|", `<div class="table-scroll" role="group" aria-label="Table, scrolls sideways" tabindex="0"><table>` + "\n<thead>\n<tr>\n<th>Day</th>\n</tr>\n</thead>\n</table></div>\n"},
		{"table rows that are short, empty-celled or escaped", "| a | b |\n|---|---|\n| x |\n| | y |\n| p \\| q | |\nr | s",
			`<div class="table-scroll" role="group" aria-label="Table, scrolls sideways" tabindex="0"><table>` + "\n<thead>\n<tr>\n<th>a</th>\n<th>b</th>\n</tr>\n</thead>\n<tbody>\n" +
				"<tr>\n<td>x</td>\n<td></td>\n</tr>\n<tr>\n<td></td>\n<td>y</td>\n</tr>\n<tr>\n<td>p | q</td>\n<td></td>\n</tr>\n<tr>\n<td>r</td>\n<td>s</td>\n</tr>\n</tbody>\n</table></div>\n"},
		{"typed table tags stay text", `&lt;table> and \<table>`, "<p>&lt;table&gt; and &lt;table&gt;</p>\n"},
		{"text is escaped", `Tom & Jerry's <3 "quotes"`, "<p>Tom &amp; Jerry's &lt;3 &quot;quotes&quot;</p>\n"},
	}
	for _, tt := range tests {
		got, err := markdownHTML(tt.give, 3)
		if err != nil || string(got) != tt.want {
			t.Errorf("%s: markdownHTML(%q) = %q, %v, want %q", tt.name, tt.give, got, err, tt.want)
		}
	}
}

// TestMarkdownRefused checks that formatting outside the short list is refused
// with a message, including every way of getting HTML or a script onto a page.
func TestMarkdownRefused(t *testing.T) {
	tests := []struct {
		name, give, want string
	}{
		{"script", "<script>alert(1)</script>", "HTML isn't supported"},
		{"inline HTML", "Hello <b onclick=alert(1)>there</b>", "HTML isn't supported"},
		{"comment", "<!-- hidden -->", "HTML isn't supported"},
		{"javascript link", "[click](javascript:alert(1))", "links must start with"},
		{"data link", "[click](data:text/html;base64,PHNjcmlwdD4=)", "links must start with"},
		{"http link", "[click](http://example.org)", "links must start with"},
		{"relative link", "[click](/admin)", "links must start with"},
		{"link by reference", "[click][a]\n\n[a]: javascript:alert(1)", "links must start with"},
		{"bare http link", "<http://example.org>", "links must start with"},
		{"link without text", "[](https://example.org)", "a link needs text"},
		{"image", "![a cat](https://example.org/cat.jpg)", "images aren't supported"},
		{"top heading", "# Title", "subheadings must start with"},
		{"underlined heading", "Title\n=====", "subheadings must start with"},
		{"small heading", "### Title", "subheadings must start with"},
		{"quote", "> quoted", "quotes"},
		{"fenced code", "```\ncode\n```", "code blocks"},
		{"indented code", "    indented", "code blocks"},
		{"code span", "use `this`", "code formatting"},
		{"divider", "one\n\n---\n\ntwo", "divider lines"},
		{"inside a list", "- item\n\n  > quoted", "quotes"},
		{"table row with too many cells", "| a |\n|---|\n| x | dropped |", "more cells"},
		{"table row with too many cells and no outer pipes", "a | b\n---|---\nx | y | z", "more cells"},
		{"bare | in a table cell", "| a |\n|---|\n| [x|y](https://example.org) |", "more cells"},
		{"HTML in a table cell", "| a |\n|---|\n| <b>x</b> |", "HTML isn't supported"},
		{"code in a table cell", "| a |\n|---|\n| `x` |", "code formatting"},
		{"bad link in a table cell", "| a |\n|---|\n| [x](javascript:alert(1)) |", "links must start with"},
	}
	for _, tt := range tests {
		got, err := markdownHTML(tt.give, 2)
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: markdownHTML(%q) = %q, %v, want an error containing %q", tt.name, tt.give, got, err, tt.want)
		}
	}
	// Several problems are all reported, each once.
	_, err := markdownHTML("> a\n\n> b\n\n# c", 2)
	if err == nil || strings.Count(err.Error(), "quotes") != 1 || !strings.Contains(err.Error(), "subheadings") {
		t.Errorf("two quotes and a heading: error = %v, want each problem once", err)
	}
}

// FuzzMarkdownHTML: whatever is typed, the HTML holds only the allowed tags and
// link addresses.
func FuzzMarkdownHTML(f *testing.F) {
	for _, seed := range []string{"**a** [b](https://c)", "<script>", "[x](javascript:1)", "## h\n- l\n1. n", "<a href='x'>", "&lt;script&gt;", "[a]: <javascript:x>\n[a]", "| a | b |\n|:--|--:|\n| *c* | [d](https://e) |", "| <table> |\n|---|\n| \\| |"} {
		f.Add(seed)
	}
	allowed := strings.NewReplacer("<p>", "", "</p>", "", "<strong>", "", "</strong>", "", "<em>", "", "</em>", "",
		"<ul>", "", "</ul>", "", "<ol>", "", "</ol>", "", "<li>", "", "</li>", "", "<h2>", "", "</h2>", "", "<br>", "", "<br />", "", "</a>", "",
		`<div class="table-scroll" role="group" aria-label="Table, scrolls sideways" tabindex="0"><table>`, "", "</table></div>", "",
		"<thead>", "", "</thead>", "", "<tbody>", "", "</tbody>", "", "<tr>", "", "</tr>", "", "<th>", "", "</th>", "", "<td>", "", "</td>", "")
	f.Fuzz(func(t *testing.T, src string) {
		got, err := markdownHTML(src, 2)
		if err != nil {
			return
		}
		rest := allowed.Replace(string(got))
		for {
			i := strings.Index(rest, "<")
			if i < 0 {
				break
			}
			rest = rest[i:]
			end := strings.Index(rest, ">")
			tag := rest
			if end >= 0 {
				tag = rest[:end+1]
			}
			ok := strings.HasPrefix(tag, `<a href="https://`) || strings.HasPrefix(tag, `<a href="mailto:`) || strings.HasPrefix(tag, `<ol start="`)
			if !ok || strings.Count(tag, `"`) > 4 || strings.Contains(tag, " on") {
				t.Fatalf("markdownHTML(%q) wrote the tag %q", src, tag)
			}
			rest = rest[1:]
		}
	})
}
