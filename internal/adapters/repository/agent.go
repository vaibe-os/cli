package repository

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

//go:embed profile.md
var guide string

//go:embed vaibe-start.md
var skill string

// Only replace profiles that match an unmodified version shipped by the CLI.
const legacyGuide = "When asked about vAIbe-OS or a vaibe instance, use the local vaibe-start skill. Before any web search, locate vaibe on PATH (command -v vaibe or Get-Command vaibe), then run vaibe --version and vaibe --help. Ask before installing anything."
const previousSkill = `---
name: vaibe-start
description: Start or resume vAIbe-OS locally, including from an empty folder. Explain setup or help someone who is stuck.
---

Locate vaibe on PATH first. Show its path, version and local help. Do not search online. If it is missing, ask about installation.
Run vaibe instance info in the current folder. If it succeeds, verify the root with the user and suggest one next step using the listed skills.
If this is a clone with missing packages, check vaibe.yaml and suggest vaibe package install from its root.
For a new instance, run vaibe instance new --help. Ask what the user wants to do, which folder and which agents they use.
Core provides shared rules, skills and checks. Project-management adds projects, members, tasks and plans and can be added later. Moving an instance requires its manifest, project files and accessible package sources.
Show the proposed command and let the user change the choices before creating anything. On cancellation leave their folder untouched.
After creation, open the exact root, change the working directory there, run vaibe instance info and confirm the enabled skills are visible. A queued editor request does not prove that the correct folder opened.
For a team, plan the instances and members first. Never publish without explicit permission.
`
const releasedSkill = previousSkill + `A broad subject leaves the first outcome undecided. Offer concrete choices and help choosing, then wait. Reuse prior answers after a pause. For a team, walk through one handoff, showing who can read each source before preparing repositories. In an installed instance use core-setup if available.
`
const begin = "<!-- vaibe-start:begin -->"
const end = "<!-- vaibe-start:end -->"

// ConfigureAgent owns one delimited block and one skill in a selected user profile.
func ConfigureAgent(name string, remove bool) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	var base, rule string
	switch name {
	case "codex":
		base = os.Getenv("CODEX_HOME")
		if base == "" {
			base = filepath.Join(home, ".codex")
		}
		rule = "AGENTS.md"
	case "claude":
		base = os.Getenv("CLAUDE_CONFIG_DIR")
		if base == "" {
			base = filepath.Join(home, ".claude")
		}
		rule = "CLAUDE.md"
	default:
		return errors.New("unsupported user profile")
	}
	if !filepath.IsAbs(base) {
		return errors.New("agent configuration path must be absolute")
	}
	if remove {
		if _, err = os.Stat(base); errors.Is(err, os.ErrNotExist) {
			return nil
		}
	} else if err = os.MkdirAll(base, 0700); err != nil {
		return err
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return err
	}
	defer root.Close()
	path := filepath.Join("skills", "vaibe-start", "SKILL.md")
	read := func(p string) ([]byte, error) {
		info, e := root.Lstat(p)
		if errors.Is(e, os.ErrNotExist) {
			return nil, nil
		}
		if e != nil {
			return nil, e
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("cannot update %s. Choose a regular file", p)
		}
		return root.ReadFile(p)
	}
	prior, err := read(rule)
	if err != nil {
		return err
	}
	old, err := read(path)
	if err != nil {
		return err
	}
	block := "\n" + begin + "\n" + guide + end + "\n"
	installed := block
	current := string(prior)
	exists := strings.Contains(current, begin) || strings.Contains(current, end)
	if exists && !strings.Contains(current, block) {
		installed = "\n" + begin + "\n" + legacyGuide + "\n" + end + "\n"
	}
	if exists && (strings.Count(current, begin) != 1 || strings.Count(current, end) != 1 || !strings.Contains(current, installed)) {
		return fmt.Errorf("preserved edited instructions in %s. Move personal changes outside the vaibe-start block before retrying", rule)
	}
	if old != nil && !bytes.Equal(old, []byte(skill)) && !bytes.Equal(old, []byte(previousSkill)) && !bytes.Equal(old, []byte(releasedSkill)) {
		return fmt.Errorf("preserved existing %s. Move your changes to a separate skill before retrying", path)
	}
	if remove {
		if exists {
			next := strings.Replace(current, installed, "", 1)
			if next == "" {
				err = root.Remove(rule)
			} else {
				err = replaceProfile(root, rule, []byte(next))
			}
			if err != nil {
				return err
			}
		}
		if old != nil {
			return root.Remove(path)
		}
		return nil
	}
	if !bytes.Equal(old, []byte(skill)) {
		if err = root.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		if err = replaceProfile(root, path, []byte(skill)); err != nil {
			return err
		}
	}
	if !exists {
		return replaceProfile(root, rule, []byte(current+block))
	}
	if installed != block {
		return replaceProfile(root, rule, []byte(strings.Replace(current, installed, block, 1)))
	}
	return nil
}

func replaceProfile(root *os.Root, path string, data []byte) error {
	tmp := path + ".vaibe-tmp"
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return root.Rename(tmp, path)
}
