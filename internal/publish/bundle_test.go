package publish

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBundleAndVersions(t *testing.T) {
	src := filepath.Join(t.TempDir(), "model.json")
	raw := `{"schema":"framework.artifact/v1","kind":"model","source":{"language":"r"},"title":"</script><script>alert(1)</script>"}`
	if err := os.WriteFile(src, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	build := func() *Bundle {
		b, e := Build(map[string]string{src: "model.json"}, "fuel-model", "Fuel <model>", "", "model", "model.json", "fw test", `<title>__FRAMEWORK_TITLE__</title><script type="application/json">__FRAMEWORK_ARTIFACT__</script>`)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { _ = os.RemoveAll(b.Dir) })
		return b
	}
	b := build()
	if b.Manifest.Representation == nil || *b.Manifest.Representation != "representation.json" {
		t.Fatal(b.Manifest)
	}
	page, _ := os.ReadFile(filepath.Join(b.Dir, "index.html"))
	if strings.Contains(string(page), "</script><script>") || !strings.Contains(string(page), "Fuel &lt;model&gt;") {
		t.Fatal(string(page))
	}
	for _, f := range b.Manifest.Files {
		data, e := os.ReadFile(filepath.Join(b.Dir, f.Path))
		if e != nil || Hash(data) != f.SHA256 || int64(len(data)) != f.Bytes {
			t.Fatalf("invalid file hash: %+v", f)
		}
	}
	root := t.TempDir()
	r, e := Folder(b, root, "https://example.org/research")
	if e != nil || r.Version != 1 || r.VersionURL != "https://example.org/research/fuel-model/v/1/" {
		t.Fatal(r, e)
	}
	r, e = Folder(b, root, "")
	if e != nil || r.Version != 1 {
		t.Fatal(r, e)
	}
	if err := os.WriteFile(src, []byte(`{"schema":"framework.artifact/v1","kind":"model","value":2}`), 0600); err != nil {
		t.Fatal(err)
	}
	r, e = Folder(build(), root, "")
	if e != nil || r.Version != 2 {
		t.Fatal(r, e)
	}
	archive, _ := os.ReadFile(filepath.Join(root, "fuel-model/v/1/model.json"))
	if string(archive) != raw {
		t.Fatal("archive changed")
	}
	var index []Manifest
	data, _ := os.ReadFile(filepath.Join(root, "index.json"))
	if json.Unmarshal(data, &index) != nil || len(index) != 1 {
		t.Fatal(string(data))
	}
}
func TestSlugAndSymlinks(t *testing.T) {
	for input, want := range map[string]string{"Fuel_Model.v2": "fuel-model-v2", "  A / B  ": "a-b", "_site": "site"} {
		if got := Slug(input); got != want {
			t.Fatal(got, want)
		}
	}
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Skip(err)
	}
	_, err := Folder(&Bundle{Dir: t.TempDir(), Manifest: Manifest{Slug: "escape"}}, root, "")
	if err == nil {
		t.Fatal("followed destination symlink")
	}
}

// A rebuilt bundle of unchanged files keeps its version: the generated
// page doesn't carry the build time
func TestRebuiltBundleKeepsItsVersion(t *testing.T) {
	src := filepath.Join(t.TempDir(), "table.csv")
	if err := os.WriteFile(src, []byte("a,b\n1,2\n"), 0600); err != nil {
		t.Fatal(err)
	}
	clock := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	now = func() time.Time { clock = clock.Add(time.Hour); return clock }
	t.Cleanup(func() { now = time.Now })
	build := func() *Bundle {
		b, e := Build(map[string]string{src: "table.csv"}, "t", "T", "", "table", "table.csv", "fw test", `<script>__FRAMEWORK_ARTIFACT__</script>`)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { _ = os.RemoveAll(b.Dir) })
		return b
	}
	root := t.TempDir()
	for _, b := range []*Bundle{build(), build()} {
		r, err := Folder(b, root, "")
		if err != nil || r.Version != 1 {
			t.Fatalf("got version %d, %v", r.Version, err)
		}
	}
}

// Folder clears only a folder that holds an earlier artifact
func TestFolderKeepsForeignFolders(t *testing.T) {
	src := filepath.Join(t.TempDir(), "table.csv")
	if err := os.WriteFile(src, []byte("a\n1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	b, err := Build(map[string]string{src: "table.csv"}, "thesis", "Thesis", "", "table", "table.csv", "fw test", `x`)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(b.Dir) })
	root := t.TempDir()
	mine := filepath.Join(root, "thesis", "chapter1.docx")
	if err := os.MkdirAll(filepath.Dir(mine), 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mine, []byte("years of work"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Folder(b, root, ""); err == nil || !strings.Contains(err.Error(), "not an earlier artifact") {
		t.Fatalf("got %v", err)
	}
	if data, err := os.ReadFile(mine); err != nil || string(data) != "years of work" {
		t.Fatal("deleted or changed a file fw didn't publish")
	}
	if _, err := os.Stat(filepath.Join(root, "thesis", "v")); err == nil {
		t.Error("made v/ in a folder it refused")
	}

	// An empty folder, and one holding an earlier artifact, are fine
	if err := os.RemoveAll(filepath.Join(root, "thesis")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "thesis"), 0750); err != nil {
		t.Fatal(err)
	}
	if r, err := Folder(b, root, ""); err != nil || r.Version != 1 {
		t.Fatal(r, err)
	}
}

// The site index is replaced only when fw wrote it
func TestIndexKeepsASitesOwnIndex(t *testing.T) {
	root := t.TempDir()
	own := map[string]string{"index.html": "<h1>My site</h1>", "index.json": `{"site":"mine"}`}
	for name, body := range own {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := Index(root); err != nil {
		t.Fatal(err)
	}
	for name, body := range own {
		if data, _ := os.ReadFile(filepath.Join(root, name)); string(data) != body {
			t.Errorf("replaced the site's own %s", name)
		}
	}

	// fw's own index, older or current, is replaced
	other := t.TempDir()
	legacy := `<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>Artifacts</title><main><h1>Artifacts</h1><ul></ul></main></html>`
	if err := os.WriteFile(filepath.Join(other, "index.html"), []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "index.json"), []byte("null"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(other, "a"), 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "a", "artifact.json"), []byte(`{"schema":"framework.bundle/v1","slug":"a","title":"A"}`), 0600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := Index(other); err != nil {
			t.Fatal(err)
		}
		if data, _ := os.ReadFile(filepath.Join(other, "index.html")); !strings.Contains(string(data), `href="a/"`) {
			t.Fatalf("run %d: index.html not replaced:\n%s", i, data)
		}
		if data, _ := os.ReadFile(filepath.Join(other, "index.json")); !strings.Contains(string(data), `"slug": "a"`) {
			t.Fatalf("run %d: index.json not replaced:\n%s", i, data)
		}
	}
}

func TestLatestHardLinkCannotRewriteArchive(t *testing.T) {
	src := filepath.Join(t.TempDir(), "report.html")
	root := t.TempDir()
	publish := func(content string) {
		if err := os.WriteFile(src, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		b, err := Build(map[string]string{src: "index.html"}, "report", "Report", "", "html", "index.html", "test", "")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(b.Dir)
		if _, err = Folder(b, root, ""); err != nil {
			t.Fatal(err)
		}
	}
	publish("one")
	archive := filepath.Join(root, "report/v/1/index.html")
	latest := filepath.Join(root, "report/index.html")
	if err := os.Remove(latest); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(archive, latest); err != nil {
		t.Skip(err)
	}
	publish("two")
	if b, err := os.ReadFile(archive); err != nil || string(b) != "one" {
		t.Fatal("archive changed", err)
	}
}
