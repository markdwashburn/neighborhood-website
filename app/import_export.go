package main

// Moving the site's content in and out as a content folder: import reads one into
// the database, export writes one as a tar archive (a single file that holds
// several files). Whole copies of the site's data are in backup.go.

import (
	"archive/tar"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"time"
)

// The folder for images inside both a content folder and the data folder.
const imagesDir = "images"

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
