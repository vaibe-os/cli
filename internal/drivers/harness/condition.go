package harness

import (
	"fmt"
	"strings"
)

type condition struct {
	parentActive bool
	matches      bool
	hasElse      bool
	line         int
}

func renderConditions(body []byte, harness string) ([]byte, error) {
	var rendered strings.Builder
	var stack []condition
	active := true
	var fence string
	lineNumber := 0
	for line := range strings.SplitAfterSeq(string(body), "\n") {
		lineNumber++
		content := strings.TrimLeft(line, " ")
		if len(line)-len(content) <= 3 {
			trimmed := strings.TrimSpace(content)
			marker := fenceMarker(trimmed)
			switch {
			case fence != "":
				if len(marker) >= len(fence) && marker[0] == fence[0] && marker == trimmed {
					fence = ""
				}
			case marker != "":
				fence = marker
			case len(trimmed) >= 7 && strings.HasPrefix(trimmed, "<!--") && strings.HasSuffix(trimmed, "-->"):
				expression := strings.TrimSpace(trimmed[4 : len(trimmed)-3])
				parts := strings.Fields(expression)
				if len(parts) == 0 {
					break
				}
				switch parts[0] {
				case "IF":
					if len(parts) != 4 || parts[1] != "harness" || parts[2] != "==" {
						return nil, fmt.Errorf("line %d: expected IF harness == <name>", lineNumber)
					}
					matches := parts[3] == harness
					stack = append(stack, condition{parentActive: active, matches: matches, line: lineNumber})
					active = active && matches
					continue
				case "ELSE":
					if len(parts) != 1 || len(stack) == 0 || stack[len(stack)-1].hasElse {
						return nil, fmt.Errorf("line %d: unexpected ELSE", lineNumber)
					}
					top := &stack[len(stack)-1]
					top.hasElse = true
					active = top.parentActive && !top.matches
					continue
				case "ENDIF":
					if len(parts) != 1 || len(stack) == 0 {
						return nil, fmt.Errorf("line %d: unexpected ENDIF", lineNumber)
					}
					active = stack[len(stack)-1].parentActive
					stack = stack[:len(stack)-1]
					continue
				}
			}
		}
		if active {
			rendered.WriteString(line)
		}
	}
	if len(stack) > 0 {
		return nil, fmt.Errorf("line %d: IF has no matching ENDIF", stack[len(stack)-1].line)
	}
	return []byte(rendered.String()), nil
}

func fenceMarker(line string) string {
	if len(line) < 3 || (line[0] != '`' && line[0] != '~') {
		return ""
	}
	length := len(line) - len(strings.TrimLeft(line, string(line[0])))
	if length < 3 {
		return ""
	}
	return line[:length]
}
