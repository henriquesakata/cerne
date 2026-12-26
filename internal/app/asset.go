package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/slug"
)

// Images of documents (F-0760) live in content/assets/, one folder with no
// subfolders. They are not entities: no id, state or event.

// ErrAsset is the sentinel of an image the backend does not take.
var ErrAsset = errors.New("image refused")

// MaxAssetBytes caps one image.
const MaxAssetBytes = 10 << 20

// assetDir is the backend folder of the images, slash-separated.
const assetDir = "content/assets"

// assetName is the one naming rule, of the UI and of push alike.
var assetName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*\.(png|jpg|jpeg|webp|gif|svg)$`)

var assetMediaTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg",
	".webp": "image/webp", ".gif": "image/gif", ".svg": "image/svg+xml",
}

// assetExt is the extension SaveAsset gives each accepted content.
var assetExt = map[string]string{
	"image/png": ".png", "image/jpeg": ".jpg", "image/webp": ".webp",
	"image/gif": ".gif", "image/svg+xml": ".svg",
}

// AssetMediaType is the media type a file name's extension, in any case, says
// it holds; empty when it is not an image cerne takes.
func AssetMediaType(name string) string {
	return assetMediaTypes[strings.ToLower(path.Ext(name))]
}

// sniffAsset is the media type of the bytes. DetectContentType does not know
// SVG, which is an XML document whose root element is <svg>.
func sniffAsset(data []byte) string {
	if t := http.DetectContentType(data); assetExt[t] != "" {
		return t
	}
	d := xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	for {
		tok, err := d.Token()
		if err != nil {
			return ""
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "svg" {
				return "image/svg+xml"
			}
			return ""
		case xml.CharData:
			if len(bytes.TrimSpace(t)) > 0 {
				return ""
			}
		}
	}
}

// assetStem is original without its extension, as a slug; "image" when nothing
// of it is left.
func assetStem(original string) string {
	s := slug.Make(strings.TrimSuffix(original, path.Ext(original)))
	if len(s) > 60 {
		s = s[:60]
	}
	if s = strings.Trim(s, "-"); s == "" {
		return "image"
	}
	return s
}

// ValidateAsset refuses, with ErrAsset, a file that cannot be stored as name:
// the name rule, the size and the content, which must be what the name says.
func ValidateAsset(name string, data []byte) error {
	want := AssetMediaType(name)
	switch {
	case want == "":
		return fmt.Errorf("%w: only PNG, JPEG, WebP, GIF or SVG images are accepted", ErrAsset)
	case !assetName.MatchString(name):
		return fmt.Errorf("%w: invalid name (lowercase letters, digits, '.', '_' and '-'); rename it to %s",
			ErrAsset, assetStem(name)+strings.ToLower(path.Ext(name)))
	case len(data) > MaxAssetBytes:
		return fmt.Errorf("%w: larger than 10 MB", ErrAsset)
	case sniffAsset(data) != want:
		return fmt.Errorf("%w: the content is not %s", ErrAsset, want)
	}
	return nil
}

// checkAssetLink refuses an image whose folder or file in the backend clone is
// a symbolic link: nothing is ever written through one.
func checkAssetLink(repoDir, rel string) error {
	for _, p := range []string{assetDir, rel} {
		fi, err := os.Lstat(filepath.Join(repoDir, filepath.FromSlash(p)))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if fi.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("%w: %s is a symbolic link in the backend", ErrAsset, p)
		}
	}
	return nil
}

// SaveAsset stores an image pasted in the UI and returns its name: the
// original one as a slug, 8 hex of the content's sha256 and the extension of
// the content. The same image under the same name is one file.
func SaveAsset(repoDir, projDir, original string, data []byte) (string, error) {
	sum := sha256.Sum256(data)
	name := assetStem(original) + "-" + hex.EncodeToString(sum[:])[:8] + assetExt[sniffAsset(data)]
	if err := ValidateAsset(name, data); err != nil {
		return "", err
	}
	rel := assetDir + "/" + name
	err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		if err := checkAssetLink(repoDir, rel); err != nil {
			return "", err
		}
		p := filepath.Join(repoDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return "", err
		}
		return "cerne: add image " + name, os.WriteFile(p, data, 0o644)
	})
	if errors.Is(err, gitback.ErrNothingToCommit) {
		err = nil // the backend already had exactly this image
	}
	if err != nil {
		return "", err
	}
	return name, nil
}
