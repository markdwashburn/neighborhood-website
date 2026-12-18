// Command render builds the site's pages from the content in its database.
//
// The database (site.db) and the images live in the data folder. The first time
// it runs, it fills an empty database from the content folder (content.json and
// images/). It then writes the finished site to the output folder, which a web
// server serves as is:
//
//	render [-data /data] [-content /content] [-out /out]
//
// Other commands:
//
//	render check     only check the content folder; change nothing
//	render import    replace the site's content with the content folder's
//	render export    write the site's content, as a content folder, to a tar archive
//	render backup    write the database and images to a tar archive
//	render restore   replace the database and images with a backup's
//
// export and backup write the archive to standard output, and restore reads one
// from standard input:
//
//	render backup > backup.tar
//	render restore < backup.tar
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	_ "time/tzdata" // time zone data built in, so the program doesn't need the image's
)

func main() {
	// A terminal can't hold an archive; say so instead of filling the screen.
	if cmd := command(os.Args[1:]); cmd == "export" || cmd == "backup" {
		if isTerminal(os.Stdout) {
			fmt.Fprintf(os.Stderr, "%s writes an archive: send it to a file, such as: render %s > %s.tar\n", cmd, cmd, cmd)
			os.Exit(2)
		}
	}
	if err := run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// isTerminal reports whether f is a terminal: a character device other than
// /dev/null, which is one too.
func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	null, err := os.Stat(os.DevNull)
	return err != nil || !os.SameFile(info, null)
}

// command returns the command named in the arguments: the first one, unless it's
// a flag (or missing), which means "render".
func command(args []string) string {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return "render"
	}
	return args[0]
}

// run carries out one command. Archives go to stdout and come from stdin; messages
// for people go to log.
func run(ctx context.Context, args []string, stdin io.Reader, stdout, log io.Writer) error {
	cmd := command(args)
	if len(args) > 0 && args[0] == cmd {
		args = args[1:]
	}
	flags := flag.NewFlagSet(cmd, flag.ContinueOnError)
	flags.SetOutput(log)
	contentDir := flags.String("content", "/content", "folder with content.json and images/")
	dataDir := flags.String("data", "/data", "folder that holds the database and the images")
	outDir := flags.String("out", "/out", "folder to write the site to; its contents are replaced")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}

	switch cmd {
	case "check":
		return check(*contentDir, log)
	case "restore":
		c, err := Restore(ctx, *dataDir, stdin)
		if err != nil {
			return err
		}
		say(log, "restored: %s\n", c.SiteName)
		return nil
	case "render", "import", "export", "backup":
	default:
		return fmt.Errorf("unknown command %q: use render, check, import, export, backup or restore", cmd)
	}

	// The remaining commands all work on the open database. Only render and import
	// may start a new one: a backup or export of a folder without a database is a
	// mistake (a wrong folder or volume name), not an empty archive.
	if cmd == "export" || cmd == "backup" {
		if _, err := os.Stat(filepath.Join(*dataDir, dbName)); err != nil {
			return fmt.Errorf("database: %w", err)
		}
	}
	st, err := OpenStore(ctx, *dataDir)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }() // each command's changes are already saved
	data, err := os.OpenRoot(*dataDir)
	if err != nil {
		return fmt.Errorf("data folder: %w", err)
	}
	defer func() { _ = data.Close() }() // files are closed as they're written
	now := time.Now()

	switch cmd {
	case "import":
		c, err := ImportContent(ctx, st, data, *contentDir, now)
		if err != nil {
			return err
		}
		say(log, "content imported: %s\n", c.SiteName)
		return nil
	case "export":
		c, err := LoadSite(ctx, st, data)
		if err != nil {
			return err
		}
		return Export(c, stdout, now)
	case "backup":
		return Backup(ctx, st, data, stdout, now)
	}
	return writeSite(ctx, st, data, *contentDir, *outDir, now, log)
}

// check reads and checks a content folder without changing anything.
func check(contentDir string, log io.Writer) error {
	content, err := os.OpenRoot(contentDir)
	if err != nil {
		return fmt.Errorf("content folder: %w", err)
	}
	c, err := Load(content)
	_ = content.Close() // read-only: closing can't lose data
	if err != nil {
		return err
	}
	say(log, "content OK: %s\n", c.SiteName)
	return nil
}

// writeSite writes the site from the database's content. An empty database is first
// filled from the content folder; after that, the database is what counts, and the
// content folder is read again only by "import".
func writeSite(ctx context.Context, st *Store, data *os.Root, contentDir, outDir string, now time.Time, log io.Writer) error {
	c, err := LoadSite(ctx, st, data)
	if errors.Is(err, errNoContent) {
		c, err = ImportContent(ctx, st, data, contentDir, now)
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%w, and there's no content folder to start from at %s", errNoContent, contentDir)
		}
		if err == nil {
			say(log, "new database: content imported from %s\n", contentDir)
		}
	}
	if err != nil {
		return err
	}

	out, err := os.OpenRoot(outDir)
	if err != nil {
		return fmt.Errorf("output folder: %w", err)
	}
	defer func() { _ = out.Close() }() // files are written and closed by WriteFile
	if err := Render(c, out, now); err != nil {
		return err
	}
	say(log, "site written: %s\n", c.SiteName)
	return nil
}

// say writes a message for the person running the command. A message that can't be
// written (a closed terminal, say) isn't a reason to fail the command.
func say(log io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(log, format, args...)
}
