package main

// Backup and restore: whole copies of the site's data (everything in the data
// folder: the database and the images).
//
// Backup writes a tar archive, a single file that holds several files. Restore
// reads one, and treats it as untrusted: only the expected file names, only regular
// files, within size limits, and checked before anything is replaced.

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"syscall"
	"time"
)

// Names used inside the data folder while a backup or restore is under way.
const (
	restoreDir   = "restore.tmp"
	oldImagesDir = "images.old"
)

// Limits on what a backup may hold when it's restored.
const (
	maxDBBytes      = 1 << 30  // the database: 1 GiB
	maxImageBytes   = 32 << 20 // one image: 32 MiB
	maxBackupImages = 10000
)

// Backup writes everything in the data folder as a tar archive: a consistent copy
// of the database (taken while other programs may be using it) and the images.
func Backup(ctx context.Context, st *Store, data *os.Root, w io.Writer, now time.Time) error {
	// An empty database isn't worth an archive, and restore would refuse it.
	if _, err := st.Content(ctx); err != nil {
		return err
	}
	snapshot, err := st.Snapshot(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = snapshot.Close() }() // read-only; closing it also deletes it

	tw := tar.NewWriter(w)
	if err := addOpenFile(tw, snapshot, dbName, now); err != nil {
		return err
	}
	images, err := fs.ReadDir(data.FS(), imagesDir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("data folder: %w", err)
	}
	for _, e := range images {
		if !e.Type().IsRegular() || !photoName.MatchString(e.Name()) {
			continue // nothing else belongs there, and restore wouldn't accept it
		}
		name := path.Join(imagesDir, e.Name())
		if err := addFileFrom(tw, data, name, now); err != nil {
			return err
		}
	}
	return tw.Close()
}

// addFileFrom adds a file in root to a backup's tar archive, under the same name.
func addFileFrom(tw *tar.Writer, root *os.Root, name string, now time.Time) error {
	f, err := root.Open(name)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }() // read-only: closing can't lose data
	return addOpenFile(tw, f, name, now)
}

// addOpenFile adds an open file to a backup's tar archive under the name as,
// readable only by its owner once unpacked.
func addOpenFile(tw *tar.Writer, f *os.File, as string, now time.Time) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	h := &tar.Header{Typeflag: tar.TypeReg, Name: as, Mode: 0o600, Size: info.Size(), ModTime: now}
	if err := tw.WriteHeader(h); err != nil {
		return err
	}
	_, err = io.Copy(tw, f)
	return err
}

// errDataInUse means the editor is running on the data folder.
var errDataInUse = errors.New("the editor is running on this data: stop it first (docker compose stop app), then try again")

// lockData marks the data folder as in use until the returned function is
// called, with a lock the operating system holds on the folder itself (nothing
// is written). The editor takes it shared for as long as it runs; restore takes
// it exclusive, which fails with errDataInUse while an editor runs, in this or
// any other container that has the same folder.
func lockData(dataDir string, exclusive bool) (func(), error) {
	dir, err := os.Open(dataDir) //nolint:gosec // the folder the operator named with -data
	if err != nil {
		return nil, fmt.Errorf("data folder: %w", err)
	}
	how := syscall.LOCK_SH
	if exclusive {
		how = syscall.LOCK_EX
	}
	if err := syscall.Flock(int(dir.Fd()), how|syscall.LOCK_NB); err != nil { //nolint:gosec // a file descriptor fits an int
		_ = dir.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errDataInUse
		}
		return nil, fmt.Errorf("data folder: %w", err)
	}
	return func() { _ = dir.Close() }, nil // closing the folder releases the lock
}
