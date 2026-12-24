package repository

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentScope(t *testing.T) {
	for _, name := range []string{"codex", "claude"} {
		t.Run(name, func(t *testing.T) {
			base := t.TempDir()
			t.Setenv("CODEX_HOME", filepath.Join(base, "codex"))
			t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(base, "claude"))
			rule := "AGENTS.md"
			other := "claude"
			if name == "claude" {
				rule = "CLAUDE.md"
				other = "codex"
			}
			path := filepath.Join(base, name, rule)
			if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
				t.Fatal(e)
			}
			write := func(p, s string) {
				if e := os.WriteFile(p, []byte(s), 0600); e != nil {
					t.Fatal(e)
				}
			}
			read := func(p string) string {
				b, e := os.ReadFile(p)
				if e != nil {
					t.Fatal(e)
				}
				return string(b)
			}
			write(path, "personal")
			run := func(remove bool) {
				if e := ConfigureAgent(name, remove); e != nil {
					t.Fatal(e)
				}
			}
			run(false)
			write(path, read(path)+"custom")
			run(false)
			if strings.Count(read(path), begin) != 1 {
				t.Fatal("duplicate rule")
			}
			skillPath := filepath.Join(filepath.Dir(path), "skills", "vaibe-start", "SKILL.md")
			write(skillPath, previousSkill)
			run(false)
			if read(skillPath) != skill {
				t.Fatal("did not update unmodified startup skill")
			}
			write(skillPath, skill+"edit")
			for _, remove := range []bool{false, true} {
				if ConfigureAgent(name, remove) == nil || read(skillPath) != skill+"edit" {
					t.Fatal("changed custom skill")
				}
			}
			write(skillPath, skill)
			run(true)
			run(true)
			if read(path) != "personalcustom" {
				t.Fatal("lost edits")
			}
			if _, err := os.Stat(filepath.Join(base, other)); !os.IsNotExist(err) {
				t.Fatal("other agent changed")
			}
		})
	}
}
