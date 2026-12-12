package skillsync

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// The descriptions R's AGENTS.md gives Framework's own skills. Other skills
// use the description in their SKILL.md front matter.
var skillDescriptions = map[string]string{
	"framework-workflow":       "Framework package initialization and notebook or script creation",
	"framework-data":           "reading and saving data with data_read() and data_save()",
	"framework-packages":       "adding and managing R packages with package_add()",
	"framework-outputs":        "saving results with the Framework package",
	"framework-cache":          "caching computations with the Framework package",
	"framework-databases":      "querying configured Framework databases",
	"framework-publishing":     "publishing artifacts with the Framework package",
	"framework-sensitive-data": "private and public folders in a privacy-sensitive project",
	"ggplot2-figures":          "accurate ggplot2 figures, from exploring data to publication",
}

var fence = regexp.MustCompile("^[ ]{0,3}(`{3,}|~{3,})")

// SkillsTable is the body of AGENTS.md's Skills section, as R writes it.
func SkillsTable(root, dir string, names []string) string {
	lines := []string{
		"Detailed instructions live in skill files, loaded on demand. Claude Code discovers",
		"them automatically; other agents should read the relevant SKILL.md before working",
		"on a matching task.",
		"",
		"| Skill | Covers | Path |",
		"|-------|--------|------|",
	}
	for _, name := range names {
		desc, ok := skillDescriptions[name]
		if !ok {
			desc = frontmatterDescription(filepath.Join(root, filepath.FromSlash(dir), name, "SKILL.md"))
		}
		lines = append(lines, fmt.Sprintf("| `%s` | %s | `%s/%s/SKILL.md` |", name, desc, dir, name))
	}
	return strings.Join(lines, "\n")
}

// frontmatterDescription is a SKILL.md's description on one line, with
// pipes escaped so the table holds.
func frontmatterDescription(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	if len(lines) < 2 || strings.TrimSpace(lines[0]) != "---" {
		return ""
	}
	for i := 1; i < len(lines) && strings.TrimSpace(lines[i]) != "---"; i++ {
		if rest, ok := strings.CutPrefix(lines[i], "description:"); ok {
			text := strings.Trim(strings.TrimSpace(rest), `"'`)
			// A folded or literal block: the indented lines that follow
			if text == ">" || text == "|" || text == ">-" || text == "|-" {
				text = ""
				for j := i + 1; j < len(lines) && strings.HasPrefix(lines[j], " "); j++ {
					text += " " + strings.TrimSpace(lines[j])
				}
			}
			return strings.ReplaceAll(strings.Join(strings.Fields(text), " "), "|", `\|`)
		}
	}
	return ""
}

// SkillsTableUpdate replaces only the generated block. Custom prose, other
// headings and examples inside fenced code blocks belong to the user.
func SkillsTableUpdate(root, dir string, names []string, dryRun bool) (string, error) {
	file := "AGENTS.md"
	if _, err := os.Lstat(filepath.Join(root, file)); os.IsNotExist(err) {
		file = "CLAUDE.md"
	}
	path := filepath.Join(root, file)
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	text := string(data)
	eol := "\n"
	if strings.Contains(text, "\r\n") {
		eol = "\r\n"
	}
	lines := strings.Split(text, eol)
	inside := ""
	for i, line := range lines {
		if inside != "" {
			if strings.HasPrefix(strings.TrimSpace(line), inside) && strings.Trim(strings.TrimSpace(line), inside[:1]) == "" {
				inside = ""
			}
			continue
		}
		if m := fence.FindStringSubmatch(line); m != nil {
			inside = m[1]
			continue
		}
		if strings.TrimSpace(line) != "## Skills" {
			continue
		}
		start := i + 1
		for start < len(lines) && strings.TrimSpace(lines[start]) == "" {
			start++
		}
		legacy := strings.Split(SkillsTable(root, dir, nil), "\n")
		end := start + len(legacy)
		if end > len(lines) || !slices.Equal(lines[start:end], legacy) {
			continue
		}
		for end < len(lines) && strings.HasPrefix(lines[end], "| `") && strings.HasSuffix(lines[end], "/SKILL.md` |") {
			end++
		}
		body := strings.ReplaceAll(SkillsTable(root, dir, names), "\n", eol)
		if strings.Join(lines[start:end], eol) == body {
			return "", nil
		}
		if !dryRun {
			out := strings.Join(slices.Concat(lines[:start], []string{body}, lines[end:]), eol)
			if err := os.WriteFile(path, []byte(out), info.Mode().Perm()); err != nil {
				return "", err
			}
		}
		return file, nil
	}
	return "", nil
}
