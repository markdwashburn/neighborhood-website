package main

// Moving content and whole copies of the site's data in and out: import and export
// (the content only, as a content folder) and backup and restore (everything in the
// data folder: the database and the images).
//
// Export and backup write a tar archive, a single file that holds several files.
// Restore reads one, and treats it as untrusted: only the expected file names, only
// regular files, within size limits, and checked before anything is replaced.

import (
	"archive/tar"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"syscall"
	"time"
)

// The folder for images inside both a content folder and the data folder.
const imagesDir = "images"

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

// ImportContent reads and checks a content folder and makes it the site's content.
// Nothing is changed unless all of it is valid.
func ImportContent(ctx context.Context, st *Store, data *os.Root, contentDir string, now time.Time) (*Content, error) {
	content, err := os.OpenRoot(contentDir)
	if err != nil {
		return nil, fmt.Errorf("content folder: %w", err)
	}
	c, err := Load(content)
	_ = content.Close() // read-only: closing can't lose data
	if err != nil {
		return nil, err
	}
	if c.Photo != nil {
		// The photo goes in before the database changes, so the database never names
		// a photo that isn't there.
		// shortcut: if the database change then fails, a photo imported under the
		// same file name as the current one has already replaced it; upgrade when
		// uploads arrive (step 3b), which give every image its own name.
		if err := writeFile(data, path.Join(imagesDir, c.Photo.File), c.Photo.Data); err != nil {
			return nil, fmt.Errorf("data folder: %w", err)
		}
	}
	if err := st.ReplaceContent(ctx, c, now); err != nil {
		return nil, err
	}
	return c, nil
}

// LoadSite returns the site's content from the database, with its photo read from
// the data folder.
func LoadSite(ctx context.Context, st *Store, data *os.Root) (*Content, error) {
	c, err := st.Content(ctx)
	if err != nil {
		return nil, err
	}
	if c.Photo != nil {
		if err := c.Photo.ReadFile(data); err != nil {
			return nil, fmt.Errorf("data folder: %w", err)
		}
	}
	return c, nil
}

// writeFile writes a file inside root, replacing any earlier one in a single step
// (a reader sees the old file or the new one, never half of it).
func writeFile(root *os.Root, name string, data []byte) error {
	if err := root.MkdirAll(path.Dir(name), 0o700); err != nil {
		return err
	}
	tmp := name + ".tmp"
	if err := root.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return root.Rename(tmp, name)
}

// Export writes the content as a tar archive of a content folder: content.json and
// the photo in images/.
func Export(c *Content, w io.Writer, now time.Time) error {
	text, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tw := tar.NewWriter(w)
	if err := addFile(tw, "content.json", append(text, '\n'), now); err != nil {
		return err
	}
	if c.Photo != nil {
		if err := addFile(tw, path.Join(imagesDir, c.Photo.File), c.Photo.Data, now); err != nil {
			return err
		}
	}
	return tw.Close()
}

// addFile adds one file to a tar archive of a content folder. Its mode lets other
// users read it once it's unpacked: the content is public, and the site's container
// reads a content folder as its own user.
func addFile(tw *tar.Writer, name string, data []byte, now time.Time) error {
	h := &tar.Header{Typeflag: tar.TypeReg, Name: name, Mode: 0o644, Size: int64(len(data)), ModTime: now}
	if err := tw.WriteHeader(h); err != nil {
		return err
	}
	_, err := tw.Write(data)
	return err
}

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

// Restore replaces everything in the data folder with a backup read from r. The
// backup is unpacked beside the current data and checked first (expected files
// only, an undamaged database this version can read, valid content, the photo
// present); the current data is replaced only if all of that passes.
//
// Nothing else may be using the database while it's replaced: stop the site first.
func Restore(ctx context.Context, dataDir string, r io.Reader) (*Content, error) {
	data, err := os.OpenRoot(dataDir)
	if err != nil {
		return nil, fmt.Errorf("data folder: %w", err)
	}
	defer func() { _ = data.Close() }() // files are closed as they're written

	if err := data.RemoveAll(restoreDir); err != nil {
		return nil, fmt.Errorf("data folder: %w", err)
	}
	if err := data.Mkdir(restoreDir, 0o700); err != nil {
		return nil, fmt.Errorf("data folder: %w", err)
	}
	defer func() { _ = data.RemoveAll(restoreDir) }() // a leftover is removed next time

	if err := unpackBackup(data, r); err != nil {
		return nil, fmt.Errorf("backup: %w", err)
	}
	c, err := checkBackup(ctx, data, filepath.Join(dataDir, restoreDir))
	if err != nil {
		return nil, fmt.Errorf("backup: %w", err)
	}
	if err := swapIn(data); err != nil {
		return nil, fmt.Errorf("data folder: %w", err)
	}
	return c, nil
}

// unpackBackup writes a backup's files into the restore folder.
func unpackBackup(data *os.Root, r io.Reader) error {
	tr := tar.NewReader(r)
	hasDB, images := false, 0
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("not a readable tar archive: %w", err)
		}
		if h.Typeflag != tar.TypeReg {
			return fmt.Errorf("%q: not a regular file", h.Name)
		}
		limit := int64(maxImageBytes)
		switch {
		case h.Name == dbName && !hasDB:
			hasDB, limit = true, maxDBBytes
		case path.Dir(h.Name) == imagesDir && photoName.MatchString(path.Base(h.Name)):
			if images++; images > maxBackupImages {
				return fmt.Errorf("more than %d images", maxBackupImages)
			}
			if err := data.MkdirAll(path.Join(restoreDir, imagesDir), 0o700); err != nil {
				return err
			}
		default:
			return fmt.Errorf("%q: not a file a backup contains", h.Name)
		}
		if err := unpackFile(data, path.Join(restoreDir, h.Name), tr, limit); err != nil {
			return fmt.Errorf("%q: %w", h.Name, err)
		}
	}
	if !hasDB {
		return fmt.Errorf("no %s in it", dbName)
	}
	return nil
}

// unpackFile writes one new file from r, refusing more than limit bytes.
func unpackFile(data *os.Root, name string, r io.Reader, limit int64) error {
	f, err := data.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(r, limit+1))
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err == nil && n > limit {
		err = fmt.Errorf("larger than %d MiB", limit>>20)
	}
	return err
}

// checkBackup checks the unpacked backup in the restore folder: the database is
// undamaged, holds only the tables this app creates, this version of the app can
// read it, and its content is valid, with its photo present.
func checkBackup(ctx context.Context, data *os.Root, dir string) (*Content, error) {
	st, err := openStoreFile(ctx, filepath.Join(dir, dbName), true)
	if err != nil {
		return nil, err
	}
	defer func() { _ = st.Close() }() // checked below; nothing is written after that
	if err := st.Verify(ctx); err != nil {
		return nil, err
	}
	unpacked, err := data.OpenRoot(restoreDir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = unpacked.Close() }() // read-only: closing can't lose data
	c, err := LoadSite(ctx, st, unpacked)
	if err != nil {
		return nil, err
	}
	return c, st.Close()
}

// swapIn replaces the current database and images with the unpacked backup's.
// The steps are renames, so it's quick, but not all-or-nothing: if it's interrupted
// (a power cut), run restore again with the same backup.
func swapIn(data *os.Root) error {
	if err := data.RemoveAll(oldImagesDir); err != nil {
		return err
	}
	if err := data.Rename(imagesDir, oldImagesDir); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := data.Rename(path.Join(restoreDir, imagesDir), imagesDir); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	// Files SQLite keeps beside a database while it's changing belong to the old
	// database; left beside the new one, they would be applied to it. So they go
	// first.
	for _, suffix := range []string{"-journal", "-wal", "-shm"} {
		if err := data.Remove(dbName + suffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if err := data.Rename(path.Join(restoreDir, dbName), dbName); err != nil {
		return err
	}
	return data.RemoveAll(oldImagesDir)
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
