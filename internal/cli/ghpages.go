package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/frameworktools/framework-cli/internal/cloud"
	"github.com/frameworktools/framework-cli/internal/project"
	pub "github.com/frameworktools/framework-cli/internal/publish"
)

// fw publish --to github copies a rendered document into the repository's
// published/ folder, commits only that folder, and pushes. The workflow that
// Framework Cloud adds to the repository deploys published/ to GitHub Pages.
// Documents never pass through the cloud.

const pagesPublicNote = "GitHub Pages sites are public, even when the repository is private."

// pagesResult is fw publish --to github --json.
type pagesResult struct {
	Driver     string  `json:"driver"`
	Version    int     `json:"version"`
	VersionURL string  `json:"version_url"`
	URL        string  `json:"url"`
	Commit     *string `json:"commit"`
	Pushed     bool    `json:"pushed"`
	// PagesEnabled is null when fw cannot ask Framework Cloud.
	PagesEnabled *bool `json:"pages_enabled"`
}

// gitRepo runs git in one repository.
type gitRepo struct {
	dir string
	// noPrompt stops git from asking for credentials without a terminal.
	noPrompt bool
}

func (g gitRepo) run(args ...string) (string, error) {
	return g.runInput(nil, args...)
}

func (g gitRepo) runInput(in io.Reader, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", g.dir}, args...)...) // #nosec G204 -- fixed git subcommands
	cmd.Stdin = in
	if g.noPrompt {
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	}
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errOut.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git %s: %s", args[0], msg)
	}
	return strings.TrimSpace(out.String()), nil
}

var githubRemote = regexp.MustCompile(`^(?:https?://(?:[^@/]+@)?github\.com/|git@github\.com:|ssh://git@github\.com/)([^/]+)/([^/]+?)(?:\.git)?/?$`)

// parseGitHubRemote returns the owner and repository of a GitHub remote URL.
func parseGitHubRemote(url string) (owner, repo string, ok bool) {
	m := githubRemote.FindStringSubmatch(strings.TrimSpace(url))
	if m == nil {
		return "", "", false
	}
	return m[1], m[2], true
}

// pagesSiteURL works out the Pages address of a repository from its name.
func pagesSiteURL(owner, repo string) string {
	host := strings.ToLower(owner) + ".github.io"
	if strings.EqualFold(repo, host) {
		return "https://" + host + "/"
	}
	return "https://" + host + "/" + repo + "/"
}

// githubRemoteOf picks the remote to push to: the current branch's
// upstream remote, then origin, then any GitHub remote. It reads the
// configured URL, before any insteadOf rewriting.
func githubRemoteOf(g gitRepo, branch string) (name, owner, repo string, err error) {
	var candidates []string
	if r, err := g.run("config", "--get", "branch."+branch+".remote"); err == nil && r != "" {
		candidates = append(candidates, r)
	}
	candidates = append(candidates, "origin")
	if all, err := g.run("remote"); err == nil {
		candidates = append(candidates, strings.Fields(all)...)
	}
	for _, r := range candidates {
		url, err := g.run("config", "--get", "remote."+r+".url")
		if err != nil {
			continue
		}
		if owner, repo, ok := parseGitHubRemote(url); ok {
			return r, owner, repo, nil
		}
	}
	return "", "", "", errors.New("this project's git repository has no GitHub remote. Create the project on GitHub first, then publish again")
}

// defaultBranch returns the remote's default branch, or "" if git cannot
// tell.
func defaultBranch(g gitRepo, remote string) string {
	if ref, err := g.run("symbolic-ref", "--short", "refs/remotes/"+remote+"/HEAD"); err == nil {
		return strings.TrimPrefix(ref, remote+"/")
	}
	out, err := g.run("ls-remote", "--symref", remote, "HEAD")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(out, "\n") {
		if rest, ok := strings.CutPrefix(line, "ref: refs/heads/"); ok {
			return strings.Fields(rest)[0]
		}
	}
	return ""
}

// pagesSlug derives the static slug for a single file.
func pagesSlug(name string) string {
	return pub.Slug(strings.TrimSuffix(name, filepath.Ext(name)))
}

// cloudPagesURL asks Framework Cloud for the repository's Pages address.
// With a project token, GET /api/v1/me reports it. Servers from before
// pages_url was added there need the project's details, read with the
// user's login. ok is false when fw cannot ask.
func (a *app) cloudPagesURL(ctx context.Context, root, flag string) (pagesURL *string, ok bool) {
	token := project.EnvValue(root, "FW_PROJECT_TOKEN")
	if token == "" {
		return nil, false
	}
	server, err := a.server(flag, cloud.ProjectScope)
	if err != nil {
		return nil, false
	}
	var me struct {
		Kind     string          `json:"kind"`
		Project  string          `json:"project"`
		PagesURL json.RawMessage `json:"pages_url"`
	}
	if err := cloud.NewClient(server.URL, token).Do(ctx, http.MethodGet, "/api/v1/me", nil, &me); err != nil || me.Kind != "project" || me.Project == "" {
		return nil, false
	}
	if me.PagesURL != nil {
		var u *string
		if json.Unmarshal(me.PagesURL, &u) != nil {
			return nil, false
		}
		return u, true
	}
	found, loggedIn := a.tokensFor(flag).Lookup(server.URL)
	if !loggedIn {
		return nil, false
	}
	detail, err := cloud.NewClient(server.URL, found.Token).Project(ctx, me.Project)
	if err != nil {
		return nil, false
	}
	if detail.GitHub == nil {
		return nil, true
	}
	return detail.GitHub.PagesURL, true
}

func (a *app) publishToGitHub(cmd *cobra.Command, opts staticPublishOptions) error {
	root, err := a.requireProject()
	if err != nil {
		return err
	}
	g := gitRepo{dir: root, noPrompt: !a.interactive}
	top, err := g.run("rev-parse", "--show-toplevel")
	if err != nil {
		return errors.New("this project is not in a git repository. Create the project on GitHub first, then publish again")
	}
	g.dir = filepath.Clean(top)
	branch, err := g.run("symbolic-ref", "--short", "HEAD")
	if err != nil {
		return errors.New("the repository is not on a branch. Check out the default branch and publish again")
	}
	remote, owner, repo, err := githubRemoteOf(g, branch)
	if err != nil {
		return err
	}

	// Resolve the push transport before confirmation. An explicit remote
	// bypasses branch.pushRemote and remote.pushDefault.
	pushURL, err := g.run("remote", "get-url", "--push", "--all", remote)
	if err != nil {
		return err
	}
	if strings.Contains(pushURL, "\n") {
		return errors.New("multiple push URLs configured; choose a single GitHub destination")
	}
	if actualOwner, actualRepo, ok := parseGitHubRemote(pushURL); ok {
		if !strings.EqualFold(actualOwner, owner) || !strings.EqualFold(actualRepo, repo) {
			return errors.New("GitHub push URL differs from the selected repository")
		}
	} else {
		// A local mirror selected with insteadOf must be the fetch target too.
		fetch, e := g.run("remote", "get-url", remote)
		if e != nil || fetch != pushURL || !filepath.IsAbs(pushURL) {
			return errors.New("cannot verify GitHub push destination")
		}
		fmt.Fprintln(cmd.ErrOrStderr(), "Using local Git mirror "+pushURL)
	}
	artifact, err := buildStatic(opts)
	if err != nil {
		return err
	}
	defer os.RemoveAll(artifact.Dir)
	slug := artifact.Manifest.Slug
	siteDir := filepath.Join(g.dir, "published")
	if err := checkOutsideSource(opts.path, filepath.Join(siteDir, slug)); err != nil {
		return err
	}
	if err := checkBundleSources(artifact, siteDir); err != nil {
		return err
	}
	errOut := cmd.ErrOrStderr()
	rel := "published/" + slug
	fmt.Fprintf(errOut, "Publishing %s (%d files) to %s/ in %s/%s on GitHub.\n", filepath.Base(opts.path), len(artifact.Manifest.Files)+1, rel, owner, repo)
	fmt.Fprintln(errOut, pagesPublicNote)
	asked, err := a.checkPrivate(cmd, root, artifact.Sources, opts.includePrivate, opts.yes)
	if err != nil {
		return err
	}
	if !asked {
		if err := a.confirm(cmd, opts.yes, "Publish it?"); err != nil {
			return err
		}
	}

	// Never silently include local edits in the publishing commit.
	protected := []string{rel}
	for _, name := range pub.ManagedIndexes(siteDir) {
		protected = append(protected, "published/"+name)
	}
	dirty, err := g.run(append([]string{"status", "--porcelain", "--untracked-files=no", "--"}, protected...)...)
	if err != nil {
		return err
	}
	if dirty != "" {
		return fmt.Errorf("published paths have local changes; commit or move them before publishing: %s", dirty)
	}
	delivered, err := pub.Folder(artifact, siteDir, "")
	if err != nil {
		return err
	}
	// Measure the complete resulting site, including every retained archive
	// and other artifact, before staging, committing, or pushing anything.
	siteBytes, sizeErr := pagesSiteSize(filepath.Join(g.dir, "published"))
	if sizeErr != nil {
		return sizeErr
	}
	if err := pagesSiteSizePolicy(siteBytes, errOut); err != nil {
		return err
	}
	wrote := sitePaths(delivered.Written)
	removed := sitePaths(delivered.Removed)
	if err := g.addForce(wrote); err != nil {
		return err
	}
	if len(removed) > 0 {
		if _, err := g.paths(removed, "add", "-u"); err != nil {
			return err
		}
	}
	if missing, err := g.notStaged(wrote); err != nil {
		return err
	} else if len(missing) > 0 {
		return fmt.Errorf("git did not stage %s", missing[0])
	}
	res := pagesResult{Driver: "github", Version: delivered.Version}
	paths := append(wrote, removed...)
	changed, err := g.run(append([]string{"diff", "--cached", "--name-only", "--"}, protected...)...)
	if err != nil {
		return err
	}
	ref := "refs/heads/" + branch
	if changed != "" {
		if _, err := g.paths(paths, "commit", "-m", "Publish "+slug); err != nil {
			return err
		}
		sha, err := g.run("rev-parse", "HEAD")
		if err != nil {
			return err
		}
		res.Commit = &sha
		args := []string{"push"}
		if _, e := g.run("rev-parse", "--verify", "@{u}"); e != nil {
			args = append(args, "-u")
		}
		if _, err = g.run(append(args, remote, "HEAD:"+ref)...); err != nil {
			return fmt.Errorf("committed %s, but pushing failed: %w. Review pending commits before pushing HEAD to %s on %s", sha[:7], err, ref, remote)
		}
		res.Pushed = true
	} else {
		// A clean index can also mean a previous push failed. Do not
		// automatically push intervening commits on an unchanged retry.
		tip, err := g.run("ls-remote", "--refs", remote, ref)
		if err != nil {
			return err
		}
		sha, _, ok := strings.Cut(tip, "\t")
		if !ok {
			return fmt.Errorf("publication is local only: %s has no %s; review pending commits and push first", remote, ref)
		}
		if _, err := g.run(append([]string{"diff", "--quiet", sha, "HEAD", "--"}, protected...)...); err != nil {
			return fmt.Errorf("cannot confirm publication on %s/%s; check remote changes and pending commits before retrying", remote, branch)
		}
	}
	if def := defaultBranch(g, remote); def != "" && def != branch {
		fmt.Fprintf(errOut, "Warning: GitHub Pages deploys only from %s, and this is %s. The document goes live once it reaches %s.\n", def, branch, def)
	}

	site := pagesSiteURL(owner, repo)
	if pagesURL, ok := a.cloudPagesURL(cmd.Context(), root, opts.urlFlag); ok {
		enabled := pagesURL != nil && *pagesURL != ""
		res.PagesEnabled = &enabled
		if enabled {
			site = strings.TrimSuffix(*pagesURL, "/") + "/"
		} else {
			server, _ := a.server(opts.urlFlag, cloud.ProjectScope)
			fmt.Fprintf(errOut, "Warning: GitHub Pages is off for this repository. Turn it on under Projects at %s/projects.\n", strings.TrimSuffix(server.URL, "/"))
		}
	}
	res.URL = site + slug + "/"
	delivered.Driver = "github"
	delivered.URL = res.URL
	delivered.VersionURL = fmt.Sprintf("%sv/%d/", res.URL, delivered.Version)
	res.VersionURL = delivered.VersionURL
	delivered.Commit = res.Commit
	a.trackExternal(cmd, artifact, delivered, opts.urlFlag, "public")

	out := cmd.OutOrStdout()
	if a.jsonOut {
		return writeJSON(out, res)
	}
	if res.Commit == nil {
		fmt.Fprintf(out, "No change: %s/ already holds this version.\n", rel)
	} else {
		fmt.Fprintf(out, "Published %s in commit %s and pushed it.\n", slug, (*res.Commit)[:7])
	}
	fmt.Fprintf(out, "Link: %s\n", res.URL)
	if res.Commit != nil {
		fmt.Fprintln(out, "GitHub Pages takes a minute or two to deploy it.")
	}
	return nil
}

func sitePaths(names []string) []string {
	paths := make([]string, len(names))
	for i, name := range names {
		paths[i] = "published/" + name
	}
	slices.Sort(paths)
	return paths
}

// paths sends the exact filenames on stdin, including deletions. This
// avoids argument size limits and treats glob characters literally.
func (g gitRepo) paths(paths []string, args ...string) (string, error) {
	return g.runInput(strings.NewReader(strings.Join(literal(paths), "\x00")+"\x00"), append(args, "--pathspec-from-file=-", "--pathspec-file-nul")...)
}

// literal stops git from reading glob characters in file names.
func literal(paths []string) []string {
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = ":(literal)" + p
	}
	return out
}

func (g gitRepo) addForce(paths []string) error {
	_, err := g.paths(paths, "add", "-f")
	return err
}

// notStaged returns the paths that are not in git's index.
func (g gitRepo) notStaged(paths []string) ([]string, error) {
	staged := map[string]bool{}
	for start := 0; start < len(paths); start += 200 {
		batch := paths[start:min(start+200, len(paths))]
		out, err := g.run(append([]string{"ls-files", "--cached", "-z", "--"}, literal(batch)...)...)
		if err != nil {
			return nil, err
		}
		for _, name := range strings.Split(out, "\x00") {
			staged[name] = true
		}
	}
	var missing []string
	for _, p := range paths {
		if !staged[p] {
			missing = append(missing, p)
		}
	}
	return missing, nil
}

const pagesWarnBytes int64 = 800_000_000
const pagesLimitBytes int64 = 1_000_000_000

func pagesSiteSize(root string) (int64, error) {
	var total int64
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("GitHub Pages site contains a symbolic link: %s", path)
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		return nil
	})
	return total, err
}
func pagesSiteSizePolicy(size int64, out io.Writer) error {
	if size > pagesLimitBytes {
		return fmt.Errorf("publishing would exceed the 1 GB GitHub Pages site limit (%d bytes, including retained versions); nothing was committed or pushed", size)
	}
	if size >= pagesWarnBytes {
		fmt.Fprintf(out, "Warning: GitHub Pages site uses %.1f MB of its 1 GB limit, including retained versions.\n", float64(size)/1e6)
	}
	return nil
}
