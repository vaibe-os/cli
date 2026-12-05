package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

var (
	accent = lipgloss.NewStyle().Foreground(lipgloss.Color("#45CFBB"))
	strong = lipgloss.NewStyle().Bold(true)
)

func (m *model) contentWidth() int {
	return max(1, min(m.width, 100)-6)
}

func (m *model) View() tea.View {
	lines := []string{" " + accent.Render(strong.Render("vAIbe")) + " / " + singleLine(m.title), ""}
	height := max(1, m.height-4)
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
			body = append(body, m.commandChoice(i == frame.cursor, child)...)
		}
		keys = "↑↓ Choose   Enter Continue   Esc Back   ? Help"
		if len(m.menu) == 1 {
			keys = "↑↓ Choose   Enter Continue   Esc Exit   ? Help"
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
		switch f.kind {
		case boolFlag:
			anchor = len(body) + m.cursor
			body = append(body,
				choice(m.cursor == 0, "Default", f.defaultValue),
				choice(m.cursor == 1, "true", ""),
				choice(m.cursor == 2, "false", ""))
			keys = "↑↓ Choose   " + keys
		case stdin:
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
	lines = append(lines, visibleLines(body, anchor, height)...)
	if m.problem != "" {
		lines = append(lines, rail(m.problem))
	}
	lines = append(lines, " "+accent.Render("└─")+"  "+keys)
	for i, line := range lines {
		lines[i] = ansi.Truncate(line, m.width, "…")
	}
	view := tea.NewView(strings.Join(lines, "\n"))
	view.AltScreen = true
	return view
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

func (m *model) commandChoice(selected bool, item *command) []string {
	if ansi.StringWidth(item.name+"  ·  "+item.usage) <= m.contentWidth() || item.usage == "" {
		return []string{choice(selected, item.name, item.usage)}
	}
	lines := []string{choice(selected, item.name, "")}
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
