package main

// The restore command: replacing the database and images with a backup's, after
// checking that the backup is one this app could have made.

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
)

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
