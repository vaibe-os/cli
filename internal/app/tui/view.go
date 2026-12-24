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
		title := frame.group.heading
		if title == "" {
			body = trail(frame.group.path[1:])
			title = "Choose a command"
		}
		body = append(body, active(title), rail(""))
		for i, note := range frame.content.notes {
			if len(frame.entries()) == 0 && frame.cursor == i {
				anchor = len(body)
			}
			for _, line := range strings.Split(ansi.Wrap(singleLine(note), m.contentWidth(), ""), "\n") {
				body = append(body, rail(line))
			}
		}
		for i, child := range frame.entries() {
			if i == frame.cursor {
				anchor = len(body)
			}
			body = append(body, m.commandChoice(i == frame.cursor, frame.group, child)...)
		}
		keys = "↑↓ Choose   Enter Continue   Esc Back   ? Help"
		if len(m.menu) == 1 {
			keys = "↑↓ Choose   Enter Continue   ? Help"
		}
		if frame.group.heading != "" {
			keys = "↑↓ Choose   Enter Continue"
			if len(m.menu) > 1 {
				keys += "   Esc Back"
			}
		}
		if frame.group.load != nil {
			keys += "   r Refresh"
			if frame.loading {
				body = append(body, rail("Loading…"))
			}
		}
	case fieldPage:
		if m.command.action != nil {
			body = []string{rail(m.command.name)}
		} else {
			body = trail(m.command.path[1:])
			for index, f := range m.command.fields[:m.field] {
				if f.required && m.values[index].set && !f.secret {
					body = append(body, rail(f.label+"  "+singleLine(m.values[index].text)))
				}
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
				case inboxMessages:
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
				body = append(body, choice(anchor == len(body), "Enter a package source", ""))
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
			if !f.required && m.command.action == nil {
				keys = "Enter Set value   Esc Back   Ctrl+U Use default"
			}
		}
	case reviewPage:
		if m.command.action != nil && !m.command.review {
			body = []string{active(m.command.name), rail("")}
			for _, line := range strings.Split(ansi.Wrap(m.command.confirm, m.contentWidth(), ""), "\n") {
				body = append(body, rail(line))
			}
			anchor = len(body) + m.cursor
			body = append(body, choice(m.cursor == 0, "Cancel", ""), choice(m.cursor == 1, "Remove", ""))
			keys = "↑↓ Choose   Enter Confirm   Esc Back"
			break
		}
		body = trail(m.command.path[1:])
		body = append(body, active("Parameters"), rail(""))
		anchor = len(body) + m.cursor
		label := "Run"
		if m.command.review {
			label = "Create instance"
			body = append(body, rail("Select a field to change it."))
			anchor++
		}
		body = append(body, choice(m.cursor == 0, label, ""))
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
			if m.cursor == i+1 {
				anchor = len(body)
			}
			if detail != "" && ansi.StringWidth(label+"  ·  "+detail) > m.contentWidth()-2 {
				body = append(body, choice(m.cursor == i+1, label, ""))
				for _, line := range strings.Split(ansi.Wrap(detail, max(1, m.contentWidth()-2), ""), "\n") {
					body = append(body, rail("  "+line))
				}
			} else {
				body = append(body, choice(m.cursor == i+1, label, detail))
			}
		}
		keys = "↑↓ Choose   Enter Open   Esc Back   ? Help"
	case outputPage:
		if m.taskRun != nil {
			body, keys = m.taskResultView()
			break
		}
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
	if ansi.StringWidth(keys)+5 > m.width {
		switch {
		case m.page == fieldPage && m.command.fields[m.field].kind == listFlag:
			keys = "↑↓ Move  Space Toggle  Enter  Esc"
		case m.page == reviewPage:
			keys = "↑↓ Move  Enter Select  Esc Back"
		case m.page == outputPage && m.cancel == nil:
			keys = "↑↓ Scroll  Esc Back"
			if m.taskRun != nil && m.taskRun.next < len(m.taskRun.steps) {
				keys += "  r Retry"
			}
		case m.page == menuPage:
			keys = "↑↓ Move  Enter Select  q Quit"
			if len(m.frame().entries()) == 0 {
				keys = "↑↓ Scroll  Esc Back  r Refresh"
			}
		}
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
	if parent.heading == "" && len(item.path) > len(parent.path)+1 {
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

func (m *model) taskResultView() ([]string, string) {
	run := m.taskRun
	body := []string{active(run.label + "  ·  " + m.status), rail("")}
	if len(run.steps) > 1 {
		var progress []string
		for i, step := range run.steps {
			switch {
			case i < run.next:
				progress = append(progress, "✓ "+step.label)
			case i == run.next:
				progress = append(progress, "› "+step.label)
			}
		}
		body = append(body, rail(strings.Join(progress, "   ")))
	}
	for _, line := range strings.Split(m.output.View(), "\n") {
		body = append(body, rail(line))
	}
	if m.cancel != nil {
		return body, "↑↓ Scroll   Ctrl+C Cancel"
	}
	keys := "↑↓ Scroll   Esc Back"
	switch {
	case run.next < len(run.steps):
		keys += "   r Retry"
		if m.canChangeListen() {
			keys += "   a Change address"
		}
	case m.taskLink() != "":
		keys += "   c Copy link   Enter Done"
	default:
		keys += "   Enter Done"
	}
	return body, keys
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
