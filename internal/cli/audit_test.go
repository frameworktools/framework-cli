package cli

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestProcessTokenRequiresItsOwnServer(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("Authorization") != "Bearer process" {
			t.Error("wrong token")
		}
		_, _ = io.WriteString(w, `{"kind":"project","project":"trial"}`)
	}))
	defer srv.Close()
	h := newHarness(t, map[string]string{"FW_PROJECT_TOKEN": "process"})
	h.app.cwd = stataDataProject(t, h.app.home, srv.URL)
	for _, url := range []string{"", "https://other.example"} {
		h.setEnv("FW_CLOUD_URL", url)
		for _, args := range [][]string{{"project", "status"}, {"data", "pull", "--dry-run"}, {"skills", "pull", "--dry-run"}, {"publish", "settings.yml", "--yes"}} {
			if _, _, err := h.run(t, "", args...); err == nil {
				t.Errorf("accepted %v", args)
			}
		}
	}
	if requests.Load() != 0 {
		t.Fatal("sent a process token to the project server")
	}
	c, _, err := h.app.projectClient(srv.URL)
	if err != nil || c.URL != srv.URL || c.Token != "process" {
		t.Fatal("explicit server override", err)
	}
	h.setEnv("FW_CLOUD_URL", srv.URL)
	if _, _, err := h.run(t, "", "project", "status"); err != nil || requests.Load() != 1 {
		t.Fatal(err)
	}
}

func TestLinkRejectsIndirectEnv(t *testing.T) {
	h := newHarness(t, nil)
	write(t, h.app.cwd, "settings.yml", "{}")
	write(t, h.app.cwd, "notes", "keep")
	if err := os.Symlink("notes", filepath.Join(h.app.cwd, ".env")); err != nil {
		t.Skip(err)
	}
	if _, _, err := h.run(t, "", "project", "link", "--from", "trial"); err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(h.app.cwd, "notes")) != "keep" {
		t.Fatal("changed link target")
	}
}

func TestStataRejectedTokenExitsAuth(t *testing.T) {
	for _, status := range []int{401, 403} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
		t.Cleanup(srv.Close)
		h := newHarness(t, nil)
		h.app.cwd = stataDataProject(t, h.app.home, srv.URL)
		for _, args := range [][]string{{"data", "pull"}, {"data", "push"}, {"pull"}, {"push"}, {"skills", "pull"}} {
			_, _, err := h.run(t, "", append(args, "--json", "--dry-run")...)
			if exitCode(err) != exitAuth {
				t.Errorf("%v: %v", args, err)
			}
		}
	}
}

func TestPullUsesOnlyReviewedSetup(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/projects/setup":
			_, _ = io.WriteString(w, `{"revision":"1","language":"stata"}`)
		case "/api/v1/projects/data":
			_, _ = io.WriteString(w, `{"revision":"1","entries":[]}`)
		case "/api/v1/projects/pull":
			if calls.Add(1) > 1 {
				w.WriteHeader(503)
				return
			}
			_, _ = io.WriteString(w, `{"spec_version":1,"name":"Trial","layers":[{"kind":"project","key":"trial","layer":{"language":"stata","type":"bare","skills":{}}}]}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	h := newHarness(t, nil)
	h.app.cwd = stataDataProject(t, h.app.home, srv.URL)
	out, _, err := h.run(t, "", "pull")
	if err != nil || calls.Load() != 1 || !strings.Contains(out, "up to date") {
		t.Fatal(out, err, calls.Load())
	}
	if _, err := os.Stat(filepath.Join(h.app.cwd, ".claude", "skills", "framework-stata")); !os.IsNotExist(err) {
		t.Fatal("applied unreviewed package fallback")
	}
}

func TestUpgradePrefersNestedLegacyProject(t *testing.T) {
	h := newHarness(t, nil)
	write(t, h.app.home, "settings.yml", "{}")
	write(t, h.app.home, "legacy/settings.do", "* legacy")
	legacy := filepath.Join(h.app.home, "legacy")
	write(t, legacy, "scripts/code.do", "")
	h.app.cwd = filepath.Join(legacy, "scripts")
	out, _, err := h.run(t, "", "project", "upgrade", "--json")
	var plan struct{ Path string }
	if err != nil || json.Unmarshal([]byte(out), &plan) != nil || plan.Path != legacy {
		t.Fatal(out, err)
	}
}

func TestResourceDirsRequireRelativeReferences(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"data_files", "a_files", "other_files"} {
		write(t, dir, name+"/fig.png", "pic")
	}
	page := []byte(`<!-- <img src="a_files/fig.png"> --><img src="./data_files/fig.png"><a href="https://example.org/other_files/fig.png">external</a>`)
	if got := resourceDirs(dir, page); len(got) != 1 || got[0] != "data_files" {
		t.Fatal(got)
	}
}

func TestZipRejectsOversizeBeforeDelivery(t *testing.T) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, name := range []string{"p/first", "p/last"} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.WriteString(w, "data"); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	raw := b.Bytes()
	// Set the last central-directory entry's uncompressed size.
	offset := bytes.LastIndex(raw, []byte("PK\x01\x02"))
	binary.LittleEndian.PutUint32(raw[offset+24:], maxZipFile+1)
	dir := t.TempDir()
	if err := unzipProject(raw, dir); err == nil || !strings.Contains(err.Error(), "256 MiB") {
		t.Fatal(err)
	}
	if items, err := os.ReadDir(dir); err != nil || len(items) != 0 {
		t.Fatal("left partial download", items, err)
	}
}
