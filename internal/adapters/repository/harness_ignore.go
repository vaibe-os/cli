package repository

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

const (
	harnessIgnoreStart = "# BEGIN vaibe harness files"
	harnessIgnoreEnd   = "# END vaibe harness files"
)

var gitignoreEscape = strings.NewReplacer(
	"\\", "\\\\", "*", "\\*", "?", "\\?", "[", "\\[", "]", "\\]", " ", "\\ ",
)

func harnessIgnore(existing string, generated map[string]string) (string, error) {
	var result strings.Builder
	var inside, seen bool
	for line := range strings.SplitAfterSeq(existing, "\n") {
		switch strings.TrimRight(line, "\r\n") {
		case harnessIgnoreStart:
			if seen {
				return "", errors.New("duplicate vaibe harness block in .gitignore")
			}
			inside, seen = true, true
		case harnessIgnoreEnd:
			if !inside {
				return "", errors.New("unexpected end of vaibe harness block in .gitignore")
			}
			inside = false
		default:
			if !inside {
				result.WriteString(line)
			}
		}
	}
	if inside {
		return "", errors.New("unterminated vaibe harness block in .gitignore")
	}
	if len(generated) == 0 {
		return result.String(), nil
	}
	if result.Len() > 0 && !strings.HasSuffix(result.String(), "\n") {
		result.WriteByte('\n')
	}
	fmt.Fprintln(&result, harnessIgnoreStart)
	fmt.Fprintln(&result, "/"+harnessIndex)
	for _, filename := range slices.Sorted(maps.Keys(generated)) {
		if strings.ContainsAny(filename, "\r\n") {
			return "", fmt.Errorf("cannot write a .gitignore entry for %q", filename)
		}
		fmt.Fprintln(&result, "/"+gitignoreEscape.Replace(filename))
	}
	fmt.Fprintln(&result, harnessIgnoreEnd)
	return result.String(), nil
}
