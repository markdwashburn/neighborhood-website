// Command render builds the site's pages from a content folder.
//
// It reads content.json and images/ from the content folder, checks them, and
// writes the finished site to the output folder, which a web server serves as is:
//
//	render -content /content -out /out
//
// With -check, it only checks the content and writes nothing. Instances use this
// before deploying, to catch content that this version of the app can't read.
package main

import (
	"flag"
	"fmt"
	"os"
	"time"
	_ "time/tzdata" // time zone data built in, so the program doesn't need the image's
)

func main() {
	contentDir := flag.String("content", "/content", "folder with content.json and images/")
	outDir := flag.String("out", "/out", "folder to write the site to; its contents are replaced")
	checkOnly := flag.Bool("check", false, "only check the content; write nothing")
	flag.Parse()

	if err := run(*contentDir, *outDir, *checkOnly); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(contentDir, outDir string, checkOnly bool) error {
	content, err := os.OpenRoot(contentDir)
	if err != nil {
		return fmt.Errorf("content folder: %w", err)
	}
	c, err := Load(content)
	_ = content.Close() // read-only: closing can't lose data
	if err != nil {
		return err
	}
	if checkOnly {
		fmt.Printf("content OK: %s\n", c.SiteName)
		return nil
	}

	out, err := os.OpenRoot(outDir)
	if err != nil {
		return fmt.Errorf("output folder: %w", err)
	}
	defer func() { _ = out.Close() }() // files are written and closed by WriteFile
	if err := Render(c, out, time.Now()); err != nil {
		return err
	}
	fmt.Printf("site written: %s\n", c.SiteName)
	return nil
}
