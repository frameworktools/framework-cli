package project

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLinkCloud(t *testing.T) {
	// FW_CLOUD_URL is always the server that issued the token: a different
	// value is replaced in place, and other lines are kept.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("FW_CLOUD_URL=https://old.example.edu\nOTHER=1"), 0o600); err != nil {
		t.Fatal(err)
	}
	added, err := LinkCloud(dir, "fw_tok", "https://new.example.edu")
	if err != nil || strings.Join(added, ",") != "FW_PROJECT_TOKEN,FW_CLOUD_URL" {
		t.Fatalf("added %v, %v", added, err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, ".env"))
	if want := "FW_CLOUD_URL=https://new.example.edu\nOTHER=1\nFW_PROJECT_TOKEN=fw_tok\n"; string(got) != want {
		t.Errorf(".env:\n%q\nwant\n%q", got, want)
	}
}

func TestLinkCloudWritesServer(t *testing.T) {
	for name, c := range map[string]struct{ in, want string }{
		"no .env":        {"", "FW_PROJECT_TOKEN=fw_tok\nFW_CLOUD_URL=https://cloud.example.edu\n"},
		"empty entries":  {"A=1\nFW_PROJECT_TOKEN=\nFW_CLOUD_URL=\nB=2\n", "A=1\nFW_PROJECT_TOKEN=fw_tok\nFW_CLOUD_URL=https://cloud.example.edu\nB=2\n"},
		"commented url":  {"A=1\n# FW_CLOUD_URL=\n", "A=1\nFW_CLOUD_URL=https://cloud.example.edu\nFW_PROJECT_TOKEN=fw_tok\n"},
		"quoted same":    {"FW_CLOUD_URL=\"https://cloud.example.edu\"\n", "FW_CLOUD_URL=\"https://cloud.example.edu\"\nFW_PROJECT_TOKEN=fw_tok\n"},
		"other settings": {"DB_HOST=localhost\n", "DB_HOST=localhost\nFW_PROJECT_TOKEN=fw_tok\nFW_CLOUD_URL=https://cloud.example.edu\n"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if c.in != "" {
				if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(c.in), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := LinkCloud(dir, "fw_tok", "https://cloud.example.edu"); err != nil {
				t.Fatal(err)
			}
			got, _ := os.ReadFile(filepath.Join(dir, ".env"))
			if string(got) != c.want {
				t.Errorf(".env:\n%q\nwant\n%q", got, c.want)
			}
		})
	}
}

// A project that already has a token keeps its .env as is: fw does not add
// a guessed FW_CLOUD_URL.
func TestLinkCloudKeepsLinkedProject(t *testing.T) {
	dir := t.TempDir()
	in := "FW_PROJECT_TOKEN=old\n"
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(in), 0o600); err != nil {
		t.Fatal(err)
	}
	added, err := LinkCloud(dir, "fw_tok", "https://cloud.example.edu")
	if err != nil || len(added) != 0 {
		t.Fatalf("added %v, %v; want nothing", added, err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, ".env")); string(got) != in {
		t.Errorf(".env changed to %q", got)
	}
}

func TestLinkCloudFillsDownloadPlaceholder(t *testing.T) {
	// Framework Cloud's project download ends .env like this
	download := "# Project settings\nDB_HOST=localhost\n\n" +
		"# Framework Cloud. To connect this project, get a project token at\n" +
		"# https://cloud.example.edu/projects/survey/computers\n" +
		"# then remove the # in front of FW_PROJECT_TOKEN below and paste it after the =.\n" +
		"FW_CLOUD_URL=https://cloud.example.edu\n" +
		"# FW_PROJECT_TOKEN=\n" +
		"\n"
	want := "# Project settings\nDB_HOST=localhost\n\n" +
		"FW_CLOUD_URL=https://cloud.example.edu\n" +
		"FW_PROJECT_TOKEN=fw_tok\n" +
		"\n"
	for name, c := range map[string]struct{ in, want string }{
		"placeholder": {download, want},
		"crlf":        {strings.ReplaceAll(download, "\n", "\r\n"), strings.ReplaceAll(want, "\n", "\r\n")},
		// Without the placeholder, the token is appended
		"absent": {"FW_CLOUD_URL=https://cloud.example.edu\n", "FW_CLOUD_URL=https://cloud.example.edu\nFW_PROJECT_TOKEN=fw_tok\n"},
		// A placeholder without the hint is still filled in place
		"bare": {"FW_CLOUD_URL=https://cloud.example.edu\n#FW_PROJECT_TOKEN=\nB=2\n", "FW_CLOUD_URL=https://cloud.example.edu\nFW_PROJECT_TOKEN=fw_tok\nB=2\n"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(c.in), 0o600); err != nil {
				t.Fatal(err)
			}
			added, err := LinkCloud(dir, "fw_tok", "https://cloud.example.edu")
			if err != nil || len(added) != 1 || added[0] != "FW_PROJECT_TOKEN" {
				t.Fatalf("added %v, %v", added, err)
			}
			got, _ := os.ReadFile(filepath.Join(dir, ".env"))
			if string(got) != c.want {
				t.Errorf(".env:\n%q\nwant\n%q", got, c.want)
			}
		})
	}
}

func TestGitignoresEnv(t *testing.T) {
	dir := t.TempDir()
	if GitignoresEnv(dir) {
		t.Error("no .gitignore: want false")
	}
	_ = os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("*.dta\n"), 0o600)
	if GitignoresEnv(dir) {
		t.Error("want false without a .env line")
	}
	_ = os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("*.dta\n.env\n"), 0o600)
	if !GitignoresEnv(dir) {
		t.Error("want true")
	}
}

func TestEnvTracked(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...) // #nosec G204 -- test-only git calls
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if EnvTracked(dir) {
		t.Error("not a repository: want false")
	}
	git("init", "-q")
	_ = os.WriteFile(filepath.Join(dir, ".env"), []byte("A=1\n"), 0o600)
	if EnvTracked(dir) {
		t.Error("untracked: want false")
	}
	git("add", ".env")
	if !EnvTracked(dir) {
		t.Error("staged: want true")
	}
}

func TestGitignoresEnvNegation(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(".env\n!.env\n"), 0o600)
	if GitignoresEnv(dir) {
		t.Error("the last .env rule un-ignores it: want false")
	}
}

func TestIgnoreEnv(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("*.dta"), 0o600)
	changed, err := IgnoreEnv(dir)
	if err != nil || !changed {
		t.Fatalf("%v %v", changed, err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, ".gitignore")) // #nosec G304 -- test path
	if string(data) != "*.dta\n\n# Secrets (added by Framework)\n.env\n" {
		t.Errorf(".gitignore = %q", data)
	}
	if changed, _ := IgnoreEnv(dir); changed {
		t.Error("a second call should change nothing")
	}

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo := t.TempDir()
	cmd := exec.Command("git", "init", "-q")
	cmd.Dir = repo
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if changed, err := IgnoreEnv(repo); err != nil || !changed {
		t.Fatalf("repository without .gitignore: %v %v", changed, err)
	}
	if !GitignoresEnv(repo) {
		t.Error("git should now ignore .env")
	}
}

// A token written into an existing, world-readable .env leaves it 0600
func TestLinkCloudTightensMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no Unix modes")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	if err := os.WriteFile(path, []byte("OTHER=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil { // #nosec G302 -- the mode under test
		t.Fatal(err)
	}
	if _, err := LinkCloud(dir, "fw_tok", "https://cloud.example.edu"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, %v", info.Mode().Perm(), err)
	}
}

func TestLinkCloudReplacesHardLink(t *testing.T) {
	dir := t.TempDir()
	notes := filepath.Join(dir, "notes")
	if err := os.WriteFile(notes, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(notes, filepath.Join(dir, ".env")); err != nil {
		t.Skip(err)
	}
	if _, err := LinkCloud(dir, "project-token", "https://example.org"); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(notes); err != nil || string(got) != "keep" {
		t.Fatal("modified shared file", err)
	}
	if EnvValue(dir, "FW_PROJECT_TOKEN") != "project-token" {
		t.Fatal("missing token")
	}
}
