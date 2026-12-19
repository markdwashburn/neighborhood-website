// Command app builds the site's pages from the content in its database and runs
// the editor. With Docker Compose, "app" below is "docker compose run --rm app".
//
// The database (site.db) and the images live in the data folder. The first time
// it runs, it fills an empty database from the content folder (content.json and
// images/). It then writes the finished site to the output folder, which a web
// server serves as is:
//
//	app render [-data /data] [-content /content] [-out /out]
//
// Other commands:
//
//	app serve     build the site, then stay running as the editor, where people
//	              sign in and change the content (-listen, -url, -keys)
//	app create-admin -email sam@example.org -name "Sam Example"
//	              add an admin and print their one-time enrollment link;
//	              with -reset, start an existing admin's sign-in over
//	app health    check that the running editor answers (for Docker)
//	app check     only check the content folder; change nothing
//	app import    replace the site's content with the content folder's
//	app export    write the site's content, as a content folder, to a tar archive
//	app backup    write the database and images to a tar archive
//	app restore   replace the database and images with a backup's
//
// export and backup write the archive to standard output, and restore reads one
// from standard input:
//
//	app backup > backup.tar
//	app restore < backup.tar
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // time zone data built in, so the program doesn't need the image's
)

func main() {
	// A terminal can't hold an archive; say so instead of filling the screen.
	if cmd := command(os.Args[1:]); cmd == "export" || cmd == "backup" {
		if isTerminal(os.Stdout) {
			fmt.Fprintf(os.Stderr, "%s writes an archive: send it to a file, such as: docker compose run --rm -T app %s > %s.tar\n", cmd, cmd, cmd)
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
	keysDir := flags.String("keys", "/keys", "folder that holds the editor's encryption key")
	listen := flags.String("listen", ":8081", "address the editor listens on")
	editorURL := flags.String("url", envOr("EDITOR_URL", "http://edit.localhost:8080"), "the editor's address, as people type it")
	email := flags.String("email", "", "create-admin: the new admin's email address")
	name := flags.String("name", "", "create-admin: the new admin's name")
	reset := flags.Bool("reset", false, "create-admin: remove an existing admin's password, authenticator and recovery codes, and print a new link")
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
		// Replacing the database under a running editor would lose what it writes.
		unlock, err := lockData(*dataDir, true)
		if err != nil {
			return err
		}
		defer unlock()
		c, err := Restore(ctx, *dataDir, stdin)
		if err != nil {
			return err
		}
		say(log, "restored: %s\n", c.SiteName)
		return nil
	case "health":
		return health(ctx, *listen)
	case "render", "serve", "create-admin", "import", "export", "backup":
	default:
		return fmt.Errorf("unknown command %q: use render, serve, create-admin, check, import, export, backup or restore", cmd)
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
	case "create-admin":
		link, err := Invite(ctx, st, 0, *email, *name, RoleAdmin, *reset, *editorURL, now)
		if err != nil {
			return err
		}
		say(log, "The admin sets up their sign-in at this link, which works once, within %.0f minutes:\n", enrollmentFor.Minutes())
		_, err = fmt.Fprintln(stdout, link)
		return err
	}

	// What's left is render and serve: both write the site, and serve then stays
	// running as the editor.
	if cmd == "serve" { // a wrong address should stop the start before anything is written
		if _, _, err := editorAddress(*editorURL); err != nil {
			return err
		}
	}
	out, err := os.OpenRoot(*outDir)
	if err != nil {
		return fmt.Errorf("output folder: %w", err)
	}
	defer func() { _ = out.Close() }() // files are written and closed by WriteFile
	if err := writeSite(ctx, st, data, out, *contentDir, now, log); err != nil {
		return err
	}
	if cmd == "render" {
		return nil
	}
	// Held for as long as the editor runs, so that a restore waits its turn.
	unlock, err := lockData(*dataDir, false)
	if err != nil {
		return err
	}
	defer unlock()
	return serve(ctx, st, data, out, *keysDir, *listen, *editorURL, log)
}

func envOr(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

// serve runs the editor until the program is told to stop (Docker sends SIGTERM),
// then lets requests in progress finish.
func serve(ctx context.Context, st *Store, data, out *os.Root, keysDir, listen, editorURL string, log io.Writer) error {
	sealer, err := OpenSealer(keysDir)
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewJSONHandler(log, nil))
	editor, err := NewServer(st, sealer, editorURL, data, out, logger)
	if err != nil {
		return err
	}
	// The limits keep a slow or stuck connection from holding the server up.
	srv := &http.Server{
		Addr:              listen,
		Handler:           editor.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    16 << 10,
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	stopped := make(chan error, 1)
	go func() {
		<-ctx.Done()
		wait, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		stopped <- srv.Shutdown(wait)
	}()
	logger.InfoContext(ctx, "editor listening", "address", listen, "url", editorURL)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("editor: %w", err)
	}
	return <-stopped
}

// health asks the editor running in this container whether it answers.
func health(ctx context.Context, listen string) error {
	_, port, err := net.SplitHostPort(listen)
	if err != nil {
		return fmt.Errorf("health: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort("127.0.0.1", port)+"/health", nil)
	if err != nil {
		return fmt.Errorf("health: %w", err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("health: %w", err)
	}
	_ = res.Body.Close() // only the status matters
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("health: the editor answered %s", res.Status)
	}
	return nil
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
func writeSite(ctx context.Context, st *Store, data, out *os.Root, contentDir string, now time.Time, log io.Writer) error {
	unlock, err := lockOutput(out)
	if err != nil {
		return err
	}
	defer unlock()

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
