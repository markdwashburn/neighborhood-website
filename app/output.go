package main

// The output folder: writing the built site's files into it while a web server
// is serving them, and taking turns at it.

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
	"sync"
	"syscall"
)

// writeFiles makes files (by their path in the folder) the whole contents of out.
// The site is being served from out meanwhile, so each file is written under
// another name and then moved into place in one step: a visitor gets the old file
// or the new one, never half of one. What an earlier build left behind is removed
// last.
func writeFiles(out *os.Root, files map[string][]byte) error {
	dirs := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			dirs[dir] = true
		}
		if err := out.MkdirAll(path.Dir(name), 0o755); err != nil {
			return fmt.Errorf("output: %w", err)
		}
		if err := out.WriteFile(name+newSuffix, files[name], 0o644); err != nil {
			return fmt.Errorf("output: %w", err)
		}
		if err := out.Rename(name+newSuffix, name); err != nil {
			return fmt.Errorf("output: %w", err)
		}
	}

	var stale []string
	err := fs.WalkDir(out.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		switch _, wanted := files[name]; {
		case err != nil:
			return err
		case name == "." || wanted || dirs[name]:
			return nil
		case entry.IsDir():
			stale = append(stale, name)
			return fs.SkipDir
		}
		stale = append(stale, name)
		return nil
	})
	if err != nil {
		return fmt.Errorf("output: %w", err)
	}
	for _, name := range stale {
		if err := out.RemoveAll(name); err != nil {
			return fmt.Errorf("output: %w", err)
		}
	}
	return nil
}

// newSuffix ends the name a file is written under before it's moved into place.
const newSuffix = ".new"

// lockOutput waits until no other process (or request) is writing the site, and
// keeps the others out until the returned function is called. The operating
// system holds the lock on the folder itself; nothing is written. Whoever changes
// the site takes it before reading the content, so the pages written last are
// always built from the newest content.
func lockOutput(out *os.Root) (func(), error) {
	// Requests in this program wait here, not in the operating system's lock
	// below: each wait there holds a thread, and the container allows few.
	outputTurn.Lock()
	dir, err := out.Open(".")
	if err != nil {
		outputTurn.Unlock()
		return nil, fmt.Errorf("output: %w", err)
	}
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX); err != nil { //nolint:gosec // a file descriptor fits an int
		_ = dir.Close()
		outputTurn.Unlock()
		return nil, fmt.Errorf("output: %w", err)
	}
	return func() {
		_ = dir.Close() // closing the folder releases the lock
		outputTurn.Unlock()
	}, nil
}

// outputTurn is this program's own queue for lockOutput.
var outputTurn sync.Mutex
