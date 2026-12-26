package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/gitback"
)

var testPNG = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR")

// F-0760 crit. 10
func TestAssetValidate(t *testing.T) {
	svg := []byte(`<?xml version="1.0"?><!-- c --><svg xmlns="http://www.w3.org/2000/svg"/>`)
	for _, ok := range []struct {
		name string
		data []byte
	}{
		{"a.png", testPNG}, {"a-b_c.1.jpg", []byte("\xff\xd8\xff\xe0")}, {"a.jpeg", []byte("\xff\xd8\xff\xe0")},
		{"a.gif", []byte("GIF89a")}, {"a.webp", []byte("RIFF\x00\x00\x00\x00WEBPVP8 ")}, {"a.svg", svg},
	} {
		if err := ValidateAsset(ok.name, ok.data); err != nil {
			t.Errorf("%s: %v", ok.name, err)
		}
	}
	for _, bad := range []struct {
		name, want string
		data       []byte
	}{
		{"Pasted image 1.png", "pasted-image-1.png", testPNG},
		{"A.PNG", "a.png", testPNG},
		{".a.png", "a.png", testPNG},
		{"a.bmp", "PNG, JPEG, WebP, GIF or SVG", testPNG},
		{"a.png", "content is not", []byte("hello")},
		{"a.jpg", "content is not", testPNG},
		{"a.svg", "content is not", []byte("<html><svg/></html>")},
		{"a.svg", "content is not", []byte("text <svg/>")},
		{"a.png", "10 MB", append(bytes.Clone(testPNG), make([]byte, MaxAssetBytes)...)},
	} {
		err := ValidateAsset(bad.name, bad.data)
		if !errors.Is(err, ErrAsset) || !strings.Contains(err.Error(), bad.want) {
			t.Errorf("%s: err = %v, want ErrAsset mentioning %q", bad.name, err, bad.want)
		}
	}
}

// F-0760 crit. 7
func TestAssetSaveNamesByContent(t *testing.T) {
	_, repoDir, projDir, _ := reconcileFixture(t)
	other := append(bytes.Clone(testPNG), 1)
	sum := sha256.Sum256(testPNG)
	want := "diagrama-de-rede-" + hex.EncodeToString(sum[:])[:8] + ".png"
	first, err := SaveAsset(repoDir, projDir, "Diagrama de Rede.PNG", testPNG)
	if err != nil || first != want {
		t.Fatalf("SaveAsset = %q, %v; want %q", first, err, want)
	}
	again, err := SaveAsset(repoDir, projDir, "Diagrama de Rede.PNG", testPNG)
	if err != nil || again != first {
		t.Fatalf("second paste = %q, %v; want %q", again, err, first)
	}
	second, err := SaveAsset(repoDir, projDir, "Diagrama de Rede.PNG", other)
	if err != nil || second == first {
		t.Fatalf("other image = %q, %v; want a different name", second, err)
	}
	entries, err := os.ReadDir(filepath.Join(repoDir, "content", "assets"))
	if err != nil || len(entries) != 2 {
		t.Fatalf("assets = %v, %v; want 2 files", entries, err)
	}
	// the extension comes from the content, and a name with no slug is "image"
	got, err := SaveAsset(repoDir, projDir, "__.jpg", testPNG)
	if err != nil || !strings.HasPrefix(got, "image-") || !strings.HasSuffix(got, ".png") {
		t.Fatalf("SaveAsset = %q, %v", got, err)
	}
	if _, err := SaveAsset(repoDir, projDir, "x.png", []byte("nope")); !errors.Is(err, ErrAsset) {
		t.Fatalf("err = %v, want ErrAsset", err)
	}
}

// F-0760 crit. 11
func TestAssetSaveNeverFollowsSymlink(t *testing.T) {
	_, repoDir, projDir, _ := reconcileFixture(t)
	outside := t.TempDir()
	writeBackendFile(t, repoDir, "content/notes/keep.md", "x\n")
	if err := os.Symlink(outside, filepath.Join(repoDir, "content", "assets")); err != nil {
		t.Skip(err)
	}
	// SaveAsset resets the clone to HEAD first, so the link must be committed.
	if _, err := gitback.CommitAndPush(repoDir, "link"); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveAsset(repoDir, projDir, "x.png", testPNG); !errors.Is(err, ErrAsset) {
		t.Fatalf("err = %v, want ErrAsset", err)
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Fatalf("wrote through the link: %v", entries)
	}
}
