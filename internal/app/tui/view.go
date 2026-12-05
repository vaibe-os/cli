package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

var (
	accent = lipgloss.NewStyle().Foreground(lipgloss.Color("#45CFBB"))
	strong = lipgloss.NewStyle().Bold(true)
)

// Half blocks give the wordmark eight pixels of height in four terminal rows.
// Each row splits the lettering into "v", "AI", and "be-OS" for styling.
var logo = [...]struct{ left, highlight, right string }{
	{"      ", " ▄▄▄  ▄▄▄▄▄", " ██                  ▄▄▄▄   ▄▄▄▄▄"},
	{"▄▄ ▄▄ ", "██ ██   █  ", " ██▄▄▄   ▄▄▄▄       ██  ██ ██    "},
	{"██ ██ ", "██▀██   █  ", " ██  ██ ██▄▄██ ▄▄▄▄ ██  ██  ▀▀▀█▄"},
	{" ▀█▀  ", "██ ██ ▄▄█▄▄", " ██▄▄█▀ ▀█▄▄▄▄      ▀█▄▄█▀ ▄▄▄▄█▀"},
}

const logoWidth = 50

func (m *model) fullLogo() bool {
	return m.width >= logoWidth && m.height >= 20
}

func (m *model) header() []string {
	var lines []string
	if m.fullLogo() {
		for _, row := range logo {
			lines = append(lines, row.left+accent.Render(row.highlight)+row.right)
		}
		lines = append(lines, "")
	} else {
		lines = append(lines, "v"+accent.Render("AI")+"be-OS")
	}
	return append(lines, singleLine(m.title), "")
}

func (m *model) contentWidth() int {
	return max(1, min(m.width, 82)-6)
}

func (m *model) bodyHeight() int {
	rows := 5
	if m.fullLogo() {
		rows += len(logo)
	}
	return max(1, m.height-rows)
}

func (m *model) View() tea.View {
	height := m.bodyHeight()
	var body []string
	var anchor int
	var keys string
	switch m.page {
	case menuPage:
		frame := m.frame()
		body = trail(frame.group.path[1:])
		body = append(body, active("Choose a command"), rail(""))
		for i, child := range frame.group.children {
			if i == frame.cursor {
				anchor = len(body)
			}
			body = append(body, m.commandChoice(i == frame.cursor, frame.group, child)...)
		}
		keys = "↑↓ Choose   Enter Continue   Esc Back   ? Help"
		if len(m.menu) == 1 {
			keys = "↑↓ Choose   Enter Continue   ? Help"
		}
	case fieldPage:
		body = trail(m.command.path[1:])
		for index, f := range m.command.fields[:m.field] {
			if f.required && m.values[index].set && !f.secret {
				body = append(body, rail(f.label+"  "+singleLine(m.values[index].text)))
			}
		}
		f := m.command.fields[m.field]
		body = append(body, active(f.label), rail(""))
		if f.usage != "" {
			for _, line := range strings.Split(ansi.Wrap(f.usage, m.contentWidth(), ""), "\n") {
				body = append(body, rail(line))
			}
			body = append(body, rail(""))
		}
		keys = "Enter Continue   Esc Back"
		switch {
		case f.picker != noPicker:
			if m.custom {
				body = append(body, rail(m.line.View()))
				break
			}
			keys = "↑↓ Choose   Enter Select   Esc Back"
			if m.loadingOptions {
				body = append(body, rail("Loading options…"))
				keys = "Esc Back"
				break
			}
			if m.optionError != "" {
				body = append(body, rail(m.optionError))
			} else if len(m.options) == 0 {
				body = append(body, rail("No available options"))
			}
			anchor = len(body) + m.cursor
			options := m.pickerOptions(f)
			if len(options) == 0 && !f.picker.customInput() {
				keys = "Esc Back"
			}
			for i, opt := range options {
				label, detail := opt.text, opt.detail
				switch f.picker {
				case networkPeers, peerMembers, teamMembers, teamTargets, inboxMessages:
					if detail != "" {
						label, detail = detail, label
					}
				}
				if label == "" {
					label, detail = detail, label
				}
				body = append(body, choice(m.cursor == i, singleLine(label), singleLine(detail)))
			}
			if f.picker.customInput() {
				label := "Enter a source"
				if f.picker == payloadInput {
					label = "Enter a file path"
				}
				body = append(body, choice(m.cursor == len(options), label, ""))
			}
		case f.kind == listFlag:
			anchor = len(body) + m.cursor
			if m.custom {
				anchor = len(body)
				body = append(body, rail("Source  "+m.line.View()))
				break
			}
			body = append(body, choice(m.cursor == 0, "Continue", ""))
			for i, option := range m.listChoices(f) {
				mark := "[ ] "
				if slices.Contains(m.values[m.field].items, option) {
					mark = "[x] "
				}
				body = append(body, choice(m.cursor == i+1, mark+option, ""))
			}
			if f.name == "package" {
				body = append(body, choice(anchor == len(body), "Add source", ""))
			}
			keys = "↑↓ Choose   Space Toggle   Enter Select   Esc Back"
		case f.kind == boolFlag:
			anchor = len(body) + m.cursor
			body = append(body,
				choice(m.cursor == 0, "Default", f.defaultValue),
				choice(m.cursor == 1, "true", ""),
				choice(m.cursor == 2, "false", ""))
			keys = "↑↓ Choose   " + keys
		case f.kind == stdin:
			anchor = len(body)
			for _, line := range strings.Split(m.multi.View(), "\n") {
				body = append(body, rail(line))
			}
			keys = "Ctrl+D Continue   Esc Back"
		default:
			anchor = len(body)
			body = append(body, rail(m.line.View()))
			if !f.required {
				keys = "Enter Set value   Esc Back   Ctrl+U Use default"
			}
		}
	case reviewPage:
		body = trail(m.command.path[1:])
		body = append(body, active("Parameters"), rail(""))
		anchor = len(body) + m.cursor
		body = append(body, choice(m.cursor == 0, "Run", ""))
		for i, index := range m.reviewFields() {
			f, v := m.command.fields[index], m.values[index]
			label := f.label
			if f.required {
				label += " *"
			}
			detail := f.defaultValue
			if v.set {
				switch {
				case f.kind == listFlag:
					detail = singleLine(strings.Join(v.items, ", "))
				case f.secret:
					detail = "Set"
				case v.text == "":
					detail = `""`
				default:
					detail = singleLine(v.text)
				}
			}
			body = append(body, choice(m.cursor == i+1, label, detail))
		}
		keys = "↑↓ Choose   Enter Open   Esc Back   ? Help"
	case outputPage:
		path := m.frame().group.path
		if m.helpFrom == nil || *m.helpFrom == reviewPage {
			path = m.command.path
		}
		status := m.status
		if m.helpFrom != nil {
			status = "Help"
		}
		body = []string{active(strings.Join(path, " ") + "  ·  " + status), rail("")}
		for _, line := range strings.Split(m.output.View(), "\n") {
			body = append(body, rail(line))
		}
		keys = "↑↓ Scroll   Ctrl+C Cancel"
		if m.cancel == nil {
			keys = "↑↓ Scroll   Esc Back"
			if len(m.values) != 0 && m.helpFrom == nil {
				keys += "   Enter Edit parameters"
			}
		}
	}
	if m.problem != "" {
		height = max(1, height-1)
	}
	lines := slices.Clone(visibleLines(body, anchor, height))
	if m.problem != "" {
		lines = append(lines, rail(m.problem))
	}
	if !m.editingText() {
		keys = "q Quit   " + keys
	}
	lines = append(lines, " "+accent.Render("└─")+"  "+keys)
	view := tea.NewView(centerScreen(m.header(), lines, m.width, m.height))
	view.AltScreen = true
	if !m.editingText() {
		view.KeyboardEnhancements.ReportAlternateKeys = true
		view.KeyboardEnhancements.ReportAllKeysAsEscapeCodes = true
	}
	return view
}

func centerScreen(header, body []string, width, height int) string {
	blockWidth := min(width, 56)
	for _, line := range body {
		blockWidth = max(blockWidth, min(width, ansi.StringWidth(line)))
	}
	margin := strings.Repeat(" ", (width-blockWidth)/2)
	lines := make([]string, max(0, (height-len(header)-len(body))/2))
	for _, line := range header {
		line = ansi.Truncate(line, width, "…")
		lines = append(lines, strings.Repeat(" ", max(0, (width-ansi.StringWidth(line))/2))+line)
	}
	for _, line := range body {
		lines = append(lines, margin+ansi.Truncate(line, blockWidth, "…"))
	}
	return strings.Join(lines, "\n")
}

func trail(steps []string) []string {
	var output []string
	for _, step := range steps {
		output = append(output, " "+accent.Render("✓")+"  "+step)
	}
	return output
}

func active(label string) string {
	return " " + accent.Render("◆") + "  " + strong.Render(label)
}

func rail(line string) string {
	return " " + accent.Render("│") + "  " + line
}

func (m *model) commandChoice(selected bool, parent, item *command) []string {
	label := item.name
	if len(item.path) > len(parent.path)+1 {
		label = strings.Join(item.path[len(parent.path):], " ")
	}
	if ansi.StringWidth(label+"  ·  "+item.usage) <= m.contentWidth() || item.usage == "" {
		return []string{choice(selected, label, item.usage)}
	}
	lines := []string{choice(selected, label, "")}
	for _, line := range strings.Split(ansi.Wrap(item.usage, max(1, m.contentWidth()-2), ""), "\n") {
		lines = append(lines, rail("  "+line))
	}
	return lines
}

func choice(selected bool, label, detail string) string {
	marker := " "
	if selected {
		marker = accent.Render("›")
		label = strong.Render(label)
	}
	if detail != "" {
		label = fmt.Sprintf("%s  ·  %s", label, detail)
	}
	return rail(marker + " " + label)
}

func visibleLines(lines []string, anchor, height int) []string {
	start := min(max(0, anchor-height+1), max(0, len(lines)-height))
	return lines[start:min(start+height, len(lines))]
}

func singleLine(s string) string {
	return strings.NewReplacer("\n", " ", "\t", " ").Replace(clean(s))
}
