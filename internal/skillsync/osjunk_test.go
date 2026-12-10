package skillsync

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// osJunk matches R's .skill_os_junk(): the five names in any letter case,
// and a case-sensitive ._ prefix
func TestOSJunkNames(t *testing.T) {
	for _, name := range []string{".DS_Store", ".ds_store", ".DS_STORE", "Thumbs.db", "THUMBS.DB", "ehthumbs.db", "EhThumbs.DB", "desktop.ini", "Desktop.ini", "Icon\r", "ICON\r", "icon\r", "._SKILL.md", "._", "._x/y"} {
		if !osJunk(name) {
			t.Errorf("%q: not junk", name)
		}
	}
	for _, name := range []string{"Icon", "Icon\n", "Icon\r\n", " Icon\r", ".DS_Store.bak", "DS_Store", "x.DS_Store", "thumbs.db.txt", "desktop.ini ", "_.x", "x._y", ".-_x", ".", "_", "SKILL.md"} {
		if osJunk(name) {
			t.Errorf("%q: junk", name)
		}
	}
}

func writeFile(t *testing.T, root, rel string, data []byte) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// A local scan skips OS junk at every depth, and junk folders whole, before
// the symlink, size, and exclusion checks, so the hash is the clean copy's
func TestScanSkipsOSJunk(t *testing.T) {
	clean := t.TempDir()
	writeFile(t, clean, "SKILL.md", []byte("---\nname: demo\n---\nBody\n"))
	writeFile(t, clean, "refs/notes.md", []byte("notes\n"))
	writeFile(t, clean, "refs/Thumbs.db.txt", []byte("kept\n"))
	want, err := Scan(clean)
	if err != nil {
		t.Fatal(err)
	}
	wantHash, err := Hash(want)
	if err != nil {
		t.Fatal(err)
	}

	dirty := t.TempDir()
	writeFile(t, dirty, "SKILL.md", []byte("---\nname: demo\n---\nBody\n"))
	writeFile(t, dirty, "refs/notes.md", []byte("notes\n"))
	writeFile(t, dirty, "refs/Thumbs.db.txt", []byte("kept\n"))
	junk := []string{".DS_Store", "refs/.ds_store", "THUMBS.DB", "refs/deep/ehthumbs.db", "Desktop.ini", "._SKILL.md", "refs/._notes.md"}
	if runtime.GOOS != "windows" {
		// Windows can't name a file with a carriage return
		junk = append(junk, "Icon\r", "refs/ICON\r")
	}
	for _, rel := range junk {
		writeFile(t, dirty, rel, []byte("junk"))
	}
	// Oversized junk is skipped before the size check
	writeFile(t, dirty, "refs/.DS_Store", make([]byte, 5<<20))
	// A junk folder is skipped whole, with whatever it holds: files a scan
	// would refuse, and names that aren't valid skill paths
	writeFile(t, dirty, "._resource/big.bin", make([]byte, 5<<20))
	writeFile(t, dirty, "refs/Thumbs.db/a b.md", []byte("not a valid skill path"))
	// Junk symlinks, to a file or a folder, are skipped before the symlink
	// check. Windows may not allow symlinks.
	symlinks := os.Symlink(filepath.Join(dirty, "SKILL.md"), filepath.Join(dirty, "._link")) == nil
	if symlinks {
		if err := os.Symlink(filepath.Join(dirty, "refs"), filepath.Join(dirty, "refs", "deep", "desktop.INI")); err != nil {
			t.Fatal(err)
		}
	}

	got, err := Scan(dirty)
	if err != nil {
		t.Fatal(err)
	}
	gotHash, err := Hash(got)
	if err != nil {
		t.Fatal(err)
	}
	if gotHash != wantHash {
		var paths []string
		for _, f := range got {
			paths = append(paths, f.Path)
		}
		t.Errorf("hash %s; want the clean copy's %s; scanned %s", gotHash, wantHash, strings.Join(paths, ", "))
	}

	// The ._ prefix is case-sensitive and nothing else is skipped: a
	// symlink that isn't junk still fails the scan
	if symlinks {
		if err := os.Symlink(filepath.Join(dirty, "SKILL.md"), filepath.Join(dirty, "_.link")); err != nil {
			t.Fatal(err)
		}
		if _, err := Scan(dirty); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Errorf("a symlink that isn't junk: %v", err)
		}
	}
}

// A bundle from Framework Cloud hashes as sent: junk names count
func TestBundleHashKeepsOSJunk(t *testing.T) {
	skill := File{Path: "SKILL.md", Content: "LS0tCm5hbWU6IGRlbW8KLS0tCg=="}
	plain, err := Hash([]File{skill})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".DS_Store", "Thumbs.db", "._SKILL.md", "refs/desktop.ini"} {
		withJunk, err := Hash([]File{skill, {Path: name, Content: "anVuaw=="}})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if withJunk == plain {
			t.Errorf("%s: a bundle's junk file didn't change the hash", name)
		}
	}
}
