package skillsync

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTableKeepsCustomInstructions(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "AGENTS.md")
	table := SkillsTable(root, "skills", nil)
	prefix := "## Skills policy\nKeep me.\n~~~markdown\n## Skills\n" + table + "\n~~~\n## Skills\nCustom instructions.\n## Skills\n\n"
	suffix := "\n### Additional instructions\nKeep these too.\n"
	if err := os.WriteFile(path, []byte(prefix+table+suffix), 0600); err != nil {
		t.Fatal(err)
	}
	for _, dry := range []bool{true, false} {
		file, err := SkillsTableUpdate(root, "skills", []string{"example"}, dry)
		if err != nil || file != "AGENTS.md" {
			t.Fatal(file, err)
		}
		b, err := os.ReadFile(path)
		if err != nil || !strings.HasPrefix(string(b), prefix) || !strings.HasSuffix(string(b), suffix) || strings.Contains(string(b), "example") == dry {
			t.Fatal(string(b), err)
		}
	}
}
