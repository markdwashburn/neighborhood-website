package main

// The pages the web server shows when it answers for the editor itself: when it
// refuses a request, or can't reach the editor. The editor can't write these as
// they're needed (it may be the thing that's down), so they're written with the
// site, complete with their own copies of the stylesheets.

import (
	"bytes"
	"fmt"
	"html/template"
)

// editorErrorDir is the folder in the output folder that holds those pages. The
// web server's settings name the files in it, and keep the folder out of the
// public site.
const editorErrorDir = "editor-error"

// editorErrors are the pages, by file name.
var editorErrors = []struct{ file, heading, message string }{
	{"wait.html", "Too many attempts", "Wait a few minutes, then try again."},
	{"unavailable.html", "The editor isn't available right now", "It may be restarting. Try again in a minute. If that doesn't help, tell the person who runs the site."},
	{"too-large.html", "Not accepted", "That's more text than a form here can take. Go back and shorten it."},
	{"not-found.html", "Page not found", "There's nothing at this address."},
}

// editorErrorFiles returns those pages and their stylesheets, by path in the
// output folder.
func editorErrorFiles(siteName string) (map[string][]byte, error) {
	siteStyle, err := appFiles.ReadFile("static/style.css")
	if err != nil {
		return nil, err
	}
	editorStyle, err := editorFiles.ReadFile("editor/editor.css")
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{
		editorErrorDir + "/style.css":  siteStyle,
		editorErrorDir + "/editor.css": editorStyle,
	}
	t, err := template.ParseFS(appFiles, "templates/editor-error.html")
	if err != nil {
		return nil, err
	}
	for _, e := range editorErrors {
		var b bytes.Buffer
		err := t.Execute(&b, struct{ SiteName, Heading, Message string }{siteName, e.heading, e.message})
		if err != nil {
			return nil, fmt.Errorf("template editor-error.html: %w", err)
		}
		files[editorErrorDir+"/"+e.file] = b.Bytes()
	}
	return files, nil
}
