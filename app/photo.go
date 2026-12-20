package main

// The page's photo: what content.json says about it, and reading and checking
// its file.

import (
	"bytes"
	"fmt"
	"image"
	_ "image/jpeg" // lets image.DecodeConfig read JPEG headers
	_ "image/png"  // and PNG headers
	"os"
	"path"
	"regexp"
	"strings"
)

// Photo is the page's one photo. Alt text is required whenever there's a photo.
type Photo struct {
	File    string  `json:"file,omitempty"`
	Alt     string  `json:"alt,omitempty"`
	Caption string  `json:"caption,omitempty"`
	Credit  *Credit `json:"credit,omitempty"`

	// Filled in by ReadFile.
	Width  int    `json:"-"`
	Height int    `json:"-"`
	Data   []byte `json:"-"`
}

// Credit names who made the photo, with an optional link to its source.
type Credit struct {
	Text string `json:"text,omitempty"`
	URL  string `json:"url,omitempty"`
}

// A photo file name: letters, digits, dots, dashes and underscores, ending in a
// supported type, in either case (phones name photos IMG_1234.JPG). No folders, so it
// can only name a file in images/.
var photoName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*\.(?i:jpg|jpeg|png)$`)

func (p *Photo) check(k *checker) {
	if !photoName.MatchString(p.File) {
		k.fail("photo.file", "must be a plain file name in images/ ending in .jpg, .jpeg or .png")
	}
	k.text("photo.alt", p.Alt, maxShortText, required) // screen readers need it
	k.text("photo.caption", p.Caption, maxLongText, optional)
	if p.Credit != nil {
		k.text("photo.credit.text", p.Credit.Text, maxShortText, required)
		k.link("photo.credit.url", p.Credit.URL)
	}
}

// ReadFile reads the photo from images/ and checks it: within the size limit, and
// really the JPEG or PNG its name says. It records the photo's size in pixels,
// which the page needs so the layout doesn't jump while the photo loads.
func (p *Photo) ReadFile(dir *os.Root) error {
	name := path.Join(imagesDir, p.File)
	data, err := readLimited(dir, name, maxPhotoBytes)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("%s: not a readable JPEG or PNG image", name)
	}
	ext := strings.TrimPrefix(path.Ext(p.File), ".")
	want := strings.ToLower(ext)
	if want == "jpg" {
		want = "jpeg" // .jpg and .jpeg are both JPEG
	}
	if format != want {
		return fmt.Errorf("%s: the file is a %s image, but its name ends in .%s", name, format, ext)
	}
	// The site gets the photo with a lowercase extension, so its type doesn't depend on
	// how a web server treats .JPG.
	p.File = strings.TrimSuffix(p.File, ext) + strings.ToLower(ext)
	p.Width, p.Height, p.Data = cfg.Width, cfg.Height, data
	return nil
}
