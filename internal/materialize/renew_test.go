package materialize

import (
	"os"
	"path/filepath"
	"testing"
)

// F-0805 crit. 10: wiki pages and images are renewed like a document, two
// writes of one command keep the last, and one that left goes.
func TestRenewalOfPagesAndImages(t *testing.T) {
	repo, docs := t.TempDir(), t.TempDir()
	write := func(dir, rel, body string) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	renew := func(manifest map[string]string, add ...func(*Renewal) error) {
		t.Helper()
		r := NewRenewal()
		defer r.Close()
		for _, f := range add {
			if err := f(r); err != nil {
				t.Fatal(err)
			}
		}
		if left, err := r.Apply(docs, manifest, nil); err != nil || len(left) > 0 {
			t.Fatalf("left %v, %v", left, err)
		}
	}
	paths := []string{"content/wiki/topic.md", "content/assets/a.png"}
	step := func(body string) func(*Renewal) error {
		return func(r *Renewal) error {
			write(repo, paths[0], body)
			write(repo, paths[1], "png "+body)
			return r.Add(repo, paths, nil, "", false, nil)
		}
	}
	manifest := map[string]string{}
	renew(manifest, step("one"), step("two"))
	for rel, want := range map[string]string{"wiki/topic.md": "two", "current/assets/a.png": "png two"} {
		if got, err := os.ReadFile(filepath.Join(docs, filepath.FromSlash(rel))); err != nil || string(got) != want || manifest[rel] == "" {
			t.Errorf("%s = %q, %v; manifest %v", rel, got, err, manifest)
		}
	}
	renew(manifest, func(r *Renewal) error {
		if err := os.Remove(filepath.Join(repo, filepath.FromSlash(paths[0]))); err != nil {
			return err
		}
		return r.Add(repo, paths, nil, "", false, manifest)
	})
	if _, err := os.Stat(filepath.Join(docs, "wiki", "topic.md")); !os.IsNotExist(err) || manifest["wiki/topic.md"] != "" {
		t.Errorf("a page that left keeps its copy: %v, manifest %v", err, manifest)
	}
}
