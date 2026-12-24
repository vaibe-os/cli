package repository

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"go.yaml.in/yaml/v3"

	"vaibe-os/cli/internal/entity"
)

func checkMarkdown(ctx context.Context, workspace *os.Root, guard entity.Guard) ([]entity.GuardFinding, error) {
	tree := workspace.FS()
	f := findings{guard: guard}
	roots := append([]string(nil), guard.Roots...)
	if guard.Workspace {
		roots = append(roots, "projects", "knowledge-base", "team", "members")
	}
	var terms map[string]bool
	if guard.Check == "glossary-terms" {
		var err error
		terms, err = glossaryTerms(tree, roots)
		if err != nil {
			return nil, err
		}
	}
	parser := goldmark.DefaultParser()
	today := time.Now()
	seen := make(map[string]bool)
	for _, root := range roots {
		if _, err := fs.Stat(tree, root); errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return f.items, err
		}
		err := fs.WalkDir(tree, root, func(file string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if entry.IsDir() {
				if file != root && skipKnowledgeDirectory(entry.Name()) {
					return fs.SkipDir
				}
				return nil
			}
			if !entry.Type().IsRegular() || !strings.EqualFold(path.Ext(file), ".md") || seen[file] {
				return nil
			}
			seen[file] = true
			reference := slices.Contains(strings.Split(file, "/"), "references")
			if guard.Check != "internal-links" && !reference {
				return nil
			}
			data, err := fs.ReadFile(tree, file)
			if err != nil {
				return err
			}
			if guard.Check == "glossary-terms" {
				return checkGlossaryFile(file, data, terms, &f)
			}
			return inspectMarkdownLinks(tree, parser, file, data, guard.Check, today, &f)
		})
		if err != nil {
			return f.items, err
		}
	}
	if guard.Check == "internal-links" && guard.Workspace {
		index, err := guardHarnessIndex(workspace)
		if err != nil {
			return f.items, err
		}
		for _, file := range slices.Sorted(maps.Keys(index)) {
			extension := strings.ToLower(path.Ext(file))
			if !nativePath(file) || (extension != ".md" && extension != ".mdc") {
				continue
			}
			data, err := readNative(workspace, file)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return f.items, err
			}
			if err := inspectMarkdownLinks(tree, parser, file, data, guard.Check, today, &f); err != nil {
				return f.items, err
			}
			for line := range strings.SplitSeq(string(data), "\n") {
				if target, ok := strings.CutPrefix(line, `Read and follow the instructions in ".vaibe/`); ok {
					if target, ok := strings.CutSuffix(target, `".`); ok {
						if err := verifyMarkdownTarget(tree, file, ".vaibe/"+target, &f); err != nil {
							return f.items, err
						}
					}
				}
			}
		}
	}

	return f.items, nil
}

func inspectMarkdownLinks(tree fs.FS, parser parser.Parser, file string, data []byte, check string, today time.Time, f *findings) error {
	var external bool
	if err := ast.Walk(parser.Parse(text.NewReader(data)), func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		var address []byte
		switch node := node.(type) {
		case *ast.Link:
			address = node.Destination
		case *ast.Image:
			address = node.Destination
		case *ast.AutoLink:
			address = node.URL(data)
		default:
			return ast.WalkContinue, nil
		}
		parsed, err := url.Parse(string(address))
		if err != nil {
			if check == "internal-links" {
				f.add(file, "invalid Markdown link: "+string(address))
			}
			return ast.WalkContinue, nil
		}
		external = external || parsed.Scheme == "http" || parsed.Scheme == "https"
		if check == "internal-links" && parsed.Scheme == "" && parsed.Host == "" && parsed.Path != "" {
			return ast.WalkContinue, verifyMarkdownTarget(tree, file, parsed.Path, f)
		}
		return ast.WalkContinue, nil
	}); err != nil {
		return err
	}
	if check == "reference-freshness" && external {
		checkReferenceDate(file, data, today, f)
	}
	return nil
}

func skipKnowledgeDirectory(name string) bool {
	switch name {
	case "_archive", "000-archive", "superseded", "results", "source-materials", "repositories":
		return true
	}
	return strings.HasPrefix(name, ".")
}

func verifyMarkdownTarget(tree fs.FS, file, destination string, f *findings) error {
	var target string
	switch {
	case strings.HasPrefix(destination, "/"):
		target = path.Clean(strings.TrimPrefix(destination, "/"))
	case strings.HasPrefix(destination, ".vaibe/"):
		target = path.Clean(destination)
	default:
		target = path.Join(path.Dir(file), destination)
	}
	if !fs.ValidPath(target) {
		f.add(file, "local link points outside the instance: "+destination)
		return nil
	}
	if _, err := fs.Stat(tree, target); errors.Is(err, fs.ErrNotExist) {
		f.add(file, "local link target is missing: "+destination)
	} else if err != nil {
		return err
	}
	return nil
}

func markdownFields(data []byte) (map[string]any, error) {
	lines := bytes.Split(data, []byte("\n"))
	if !bytes.Equal(bytes.TrimSuffix(lines[0], []byte("\r")), []byte("---")) {
		return nil, nil
	}
	for i := 1; i < len(lines); i++ {
		if bytes.Equal(bytes.TrimSuffix(lines[i], []byte("\r")), []byte("---")) {
			var fields map[string]any
			err := yaml.Unmarshal(bytes.Join(lines[1:i], []byte("\n")), &fields)
			return fields, err
		}
	}
	return nil, errors.New("Markdown frontmatter has no closing delimiter")
}

func checkReferenceDate(file string, data []byte, today time.Time, f *findings) {
	fields, err := markdownFields(data)
	if err != nil {
		f.add(file, "cannot read references_checked from frontmatter: "+err.Error())
		return
	}
	checked, err := time.Parse(time.DateOnly, stringField(fields, "references_checked"))
	if err != nil {
		f.add(file, "external references require a quoted references_checked date for review")
	} else if checked.After(today) {
		f.add(file, "references_checked is in the future")
	} else if checked.Before(today.AddDate(0, -18, 0).Truncate(24 * time.Hour)) {
		f.add(file, "external references were last reviewed more than 18 months ago")
	}
}

func glossaryTerms(tree fs.FS, roots []string) (map[string]bool, error) {
	terms := make(map[string]bool)
	for _, root := range roots {
		for _, candidate := range []string{"glossary.md", "docs/glossary.md", "skills/glossary/SKILL.md"} {
			data, err := readRegular(tree, path.Join(root, candidate))
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
			for line := range strings.SplitSeq(string(data), "\n") {
				line = strings.TrimSpace(line)
				switch {
				case strings.HasPrefix(line, "#"):
					terms[normalizeTerm(strings.TrimLeft(line, "#"))] = true
				case strings.HasPrefix(line, "|"):
					cell, _, _ := strings.Cut(line[1:], "|")
					terms[normalizeTerm(cell)] = true
				}
			}
		}
	}
	return terms, nil
}

func checkGlossaryFile(file string, data []byte, glossary map[string]bool, f *findings) error {
	fields, err := markdownFields(data)
	if err != nil {
		f.add(file, "cannot read terms from frontmatter: "+err.Error())
		return nil
	}
	raw, declared := fields["terms"]
	if !declared {
		return nil
	}
	terms, ok := stringList(raw)
	if !ok {
		f.add(file, "terms must be an array of nonempty strings")
		return nil
	}
	for _, term := range terms {
		if !glossary[normalizeTerm(term)] {
			f.add(file, "declared term is missing from the glossary: "+term)
		}
	}
	return nil
}

func normalizeTerm(term string) string {
	return strings.ToLower(strings.Trim(strings.TrimSpace(term), "`* "))
}
