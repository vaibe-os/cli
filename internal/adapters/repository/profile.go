package repository

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func (Instances) Profile(root string) (name, summary string, err error) {
	doc, _, err := readInstance(root)
	if err != nil {
		return "", "", err
	}
	var profile struct{ Name, Summary string }
	err = doc.Decode(&profile)
	return profile.Name, profile.Summary, err
}

func appendIgnorePatterns(root string, patterns ...string) error {
	path := filepath.Join(root, ".gitignore")
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	existing := make(map[string]bool)
	for line := range strings.SplitSeq(string(data), "\n") {
		existing[strings.TrimSpace(line)] = true
	}
	var addition strings.Builder
	for _, pattern := range patterns {
		if !existing[pattern] {
			addition.WriteString(pattern + "\n")
		}
	}
	if addition.Len() == 0 {
		return nil
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	prefix := ""
	if len(data) > 0 && data[len(data)-1] != '\n' {
		prefix = "\n"
	}
	_, err = file.WriteString(prefix + addition.String())
	return errors.Join(err, file.Close())
}
