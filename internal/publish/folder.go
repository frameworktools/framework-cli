package publish

import (
	"encoding/json"
	"fmt"
	"html"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
)

type Receipt struct {
	// Paths relative to the site root, for staging only the delivered files.
	NewVersion bool     `json:"-"`
	Written    []string `json:"-"`
	Removed    []string `json:"-"`
	Driver     string   `json:"driver"`
	URL        string   `json:"url"`
	Version    int      `json:"version"`
	VersionURL string   `json:"version_url"`
	Location   string   `json:"location,omitempty"`
	Commit     *string  `json:"commit,omitempty"`
}

// Copy rejects symlinks in either tree. Static destinations must not escape the site.
func Copy(src, dst string) error {
	if info, err := os.Lstat(dst); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("destination is a symbolic link: %s", dst)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("source is a symbolic link: %s", src)
	}
	if info.IsDir() {
		if err = os.MkdirAll(dst, 0750); err != nil {
			return err
		}
		rows, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if err = Copy(filepath.Join(src, row.Name()), filepath.Join(dst, row.Name())); err != nil {
				return err
			}
		}
		return nil
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	// Replace the entry itself. A hard link in the latest copy must not
	// let a republish change the archive (or any unrelated file).
	return writePublished(dst, data)
}

func writePublished(dst string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(dst), ".fw-publish-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Chmod(0644) // #nosec G302 -- published web files
	}
	if closeErr := f.Close(); err != nil {
		return err
	} else if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), dst)
}

// Folder keeps every delivered bundle in an immutable v/N directory.
func Folder(b *Bundle, root, url string) (Receipt, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return Receipt{}, err
	}
	// Check every existing ancestor before creating directories.
	for p := filepath.Join(abs, b.Manifest.Slug, "v"); ; p = filepath.Dir(p) {
		// macOS links /var, /tmp, and /etc into /private.
		systemLink := runtime.GOOS == "darwin" && (p == "/var" || p == "/tmp" || p == "/etc")
		if st, e := os.Lstat(p); e == nil && st.Mode()&os.ModeSymlink != 0 && !systemLink {
			return Receipt{}, fmt.Errorf("destination contains a symbolic link: %s", p)
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	for _, name := range []string{"index.html", "index.json"} {
		if st, e := os.Lstat(filepath.Join(abs, name)); e == nil && st.Mode()&os.ModeSymlink != 0 {
			return Receipt{}, fmt.Errorf("site index is a symbolic link: %s", name)
		}
	}
	dest := filepath.Join(abs, b.Manifest.Slug)
	versions := filepath.Join(dest, "v")
	// A republish clears the folder's latest copy, so the folder must be
	// empty or hold an earlier artifact
	if ok, err := clearable(dest); err != nil {
		return Receipt{}, err
	} else if !ok {
		return Receipt{}, fmt.Errorf("%s is not an earlier artifact, and publishing there would replace its files. Choose another --slug or destination", dest)
	}
	if err = os.MkdirAll(versions, 0750); err != nil {
		return Receipt{}, err
	}
	n := 1
	rows, err := os.ReadDir(versions)
	if err != nil {
		return Receipt{}, err
	}
	for _, r := range rows {
		v, e := strconv.Atoi(r.Name())
		if e == nil && v >= n {
			n = v + 1
		}
	}
	res := Receipt{Driver: "folder", Location: dest}
	var old Manifest
	oldData, e := os.ReadFile(filepath.Join(dest, "artifact.json"))
	if e != nil && !os.IsNotExist(e) {
		return Receipt{}, e
	}
	if e == nil {
		if json.Unmarshal(oldData, &old) != nil || old.Slug != b.Manifest.Slug || n == 1 {
			return Receipt{}, fmt.Errorf("invalid or missing archive for %s", dest)
		}
		previous := filepath.Join(versions, strconv.Itoa(n-1))
		if err := verifyCopy(previous, old, oldData, false); err != nil {
			return Receipt{}, err
		}
		if err := verifyCopy(dest, old, oldData, true); err != nil {
			return Receipt{}, err
		}
	}
	same := old.Schema != "" && reflect.DeepEqual(old.Files, b.Manifest.Files) && old.Title == b.Manifest.Title && reflect.DeepEqual(old.Description, b.Manifest.Description) && old.Kind == b.Manifest.Kind
	if same {
		n--
		b.Manifest = old
		if err := os.WriteFile(filepath.Join(b.Dir, "artifact.json"), oldData, 0644); err != nil { // #nosec G306 -- published manifest
			return Receipt{}, err
		}
	} else {
		archive := filepath.Join(versions, strconv.Itoa(n))
		if err = os.Mkdir(archive, 0750); err != nil {
			return Receipt{}, err
		}
		if err = Copy(b.Dir, archive); err != nil {
			_ = os.RemoveAll(archive)
			return Receipt{}, err
		}
	}
	res.NewVersion = !same
	res.Version = n
	slug := b.Manifest.Slug
	current := map[string]bool{}
	for _, f := range b.Manifest.Files {
		current[f.Path] = true
	}
	current["artifact.json"] = true
	// Old names were verified against a walk, never remove a whole subtree.
	for _, f := range old.Files {
		if current[f.Path] {
			continue
		}
		p := filepath.Join(dest, filepath.FromSlash(f.Path))
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return Receipt{}, err
		}
		res.Removed = append(res.Removed, slug+"/"+f.Path)
		for parent := filepath.Dir(p); parent != dest; parent = filepath.Dir(parent) {
			if os.Remove(parent) != nil {
				break
			}
		}
	}
	if err = Copy(b.Dir, dest); err != nil {
		return Receipt{}, err
	}
	for name := range current {
		res.Written = append(res.Written, slug+"/"+name)
		if res.NewVersion {
			res.Written = append(res.Written, fmt.Sprintf("%s/v/%d/%s", slug, n, name))
		}
	}
	res.Written = append(res.Written, ManagedIndexes(abs)...)
	if err = Index(abs); err != nil {
		return Receipt{}, err
	}
	if url != "" {
		res.URL = strings.TrimRight(url, "/") + "/" + b.Manifest.Slug + "/"
		res.VersionURL = res.URL + "v/" + strconv.Itoa(n) + "/"
	}
	return res, nil
}

// verifyCopy checks the immutable archive and the latest copy before any
// replacement. Missing latest files can be restored from the verified bundle.
func verifyCopy(dir string, m Manifest, raw []byte, latest bool) error {
	want := map[string]string{"artifact.json": Hash(raw)}
	for _, f := range m.Files {
		first, _, _ := strings.Cut(f.Path, "/")
		if !fs.ValidPath(f.Path) || f.Path == "." || !filepath.IsLocal(f.Path) || strings.Contains(f.Path, "\\") || strings.EqualFold(first, "v") || strings.EqualFold(first, "artifact.json") {
			return fmt.Errorf("invalid published path %q", f.Path)
		}
		want[f.Path] = f.SHA256
	}
	inside, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer inside.Close()
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if latest && rel == "v" {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("unsupported published file %s", p)
		}
		if _, listed := want[rel]; !listed && (rel == ".DS_Store" || rel == "Thumbs.db" || rel == "desktop.ini") {
			return nil
		}
		if _, ok := want[rel]; !ok {
			return fmt.Errorf("unrecognized file %s; move it outside the published artifact first", p)
		}
		data, err := inside.ReadFile(filepath.FromSlash(rel))
		if err != nil {
			return err
		}
		if Hash(data) != want[rel] {
			return fmt.Errorf("published file changed: %s", p)
		}
		delete(want, rel)
		return nil
	})
	if err != nil {
		return err
	}
	if !latest && len(want) > 0 {
		return fmt.Errorf("incomplete archive: %s", dir)
	}
	return nil
}

// ManagedIndexes lists the index paths Index is allowed to write.
func ManagedIndexes(root string) []string {
	var names []string
	for _, name := range []string{"index.html", "index.json"} {
		if ownIndex(root, name) {
			names = append(names, name)
		}
	}
	return names
}

// isArtifact reports whether dir holds a framework.bundle/v1 artifact.json.
func isArtifact(dir string) bool {
	data, err := os.ReadFile(filepath.Join(dir, "artifact.json"))
	if err != nil {
		return false
	}
	var m Manifest
	return json.Unmarshal(data, &m) == nil && m.Schema == "framework.bundle/v1"
}

// clearable reports whether dest is missing, empty (but for .DS_Store and
// the like), or an earlier artifact:
// one with artifact.json, or only the v/N archives a publish stopped
// partway left.
func clearable(dest string) (bool, error) {
	rows, err := os.ReadDir(dest)
	if os.IsNotExist(err) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if isArtifact(dest) {
		return true, nil
	}
	// Files the system's file browser leaves don't count
	kept := rows[:0]
	for _, r := range rows {
		if n := r.Name(); n != ".DS_Store" && n != "Thumbs.db" && n != "desktop.ini" {
			kept = append(kept, r)
		}
	}
	rows = kept
	if len(rows) == 0 {
		return true, nil
	}
	if len(rows) != 1 || rows[0].Name() != "v" || !rows[0].IsDir() {
		return false, nil
	}
	versions, err := os.ReadDir(filepath.Join(dest, "v"))
	if err != nil {
		return false, err
	}
	for _, v := range versions {
		if _, e := strconv.Atoi(v.Name()); e != nil || !v.IsDir() || !isArtifact(filepath.Join(dest, "v", v.Name())) {
			return false, nil
		}
	}
	return true, nil
}

// indexMarker marks the site index fw writes.
const indexMarker = `<meta name="generator" content="framework-cli">`

// legacyIndex is how the index from earlier fw releases starts.
const legacyIndex = `<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>Artifacts</title><main><h1>Artifacts</h1><ul>`

// ownIndex reports whether fw may write root's index file name: it is
// missing, or fw wrote it.
func ownIndex(root, name string) bool {
	data, err := os.ReadFile(filepath.Join(root, name))
	if os.IsNotExist(err) {
		return true
	}
	if err != nil {
		return false
	}
	if name == "index.html" {
		return strings.Contains(string(data), indexMarker) || strings.HasPrefix(string(data), legacyIndex)
	}
	var rows []Manifest
	if json.Unmarshal(data, &rows) != nil {
		return false
	}
	for _, m := range rows {
		if m.Schema != "framework.bundle/v1" {
			return false
		}
	}
	return true
}

// Index writes root's index.html and index.json, listing its artifacts. A
// file of that name fw didn't write is left alone.
func Index(root string) error {
	for _, name := range []string{"index.html", "index.json"} {
		if st, e := os.Lstat(filepath.Join(root, name)); e == nil && st.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("site index is a symbolic link: %s", name)
		}
	}

	rows, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	var manifests []Manifest
	page := "<!doctype html><html lang=\"en\"><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width\">" + indexMarker + "<title>Artifacts</title><main><h1>Artifacts</h1><ul>"
	for _, r := range rows {
		if !r.IsDir() {
			continue
		}
		data, e := os.ReadFile(filepath.Join(root, r.Name(), "artifact.json"))
		if e != nil {
			continue
		}
		var m Manifest
		if json.Unmarshal(data, &m) != nil || m.Schema != "framework.bundle/v1" {
			continue
		}
		manifests = append(manifests, m)
		page += "<li><a href=\"" + html.EscapeString(m.Slug) + "/\">" + html.EscapeString(m.Title) + "</a></li>"
	}
	data, _ := json.MarshalIndent(manifests, "", "  ")
	if ownIndex(root, "index.json") {
		if err = writePublished(filepath.Join(root, "index.json"), data); err != nil {
			return err
		}
	}
	if ownIndex(root, "index.html") {
		return writePublished(filepath.Join(root, "index.html"), []byte(page+"</ul></main></html>"))
	}
	return nil
}
