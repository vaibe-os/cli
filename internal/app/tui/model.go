package tui

import (
	"context"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/urfave/cli/v3"
)

type page uint8

const (
	menuPage page = iota
	fieldPage
	reviewPage
	outputPage
)

type menuFrame struct {
	group  *command
	cursor int
}

type outputTick struct{ transcript *transcript }

type model struct {
	ctx    context.Context
	newCLI func() *cli.Command
	title  string
	menu   []menuFrame
	page   page
	width  int
	height int

	command *command
	values  []value
	field   int
	editing bool
	cursor  int
	problem string
	line    textinput.Model
	multi   textarea.Model

	output   viewport.Model
	log      *transcript
	revision uint64
	status   string
	cancel   context.CancelFunc
	done     <-chan struct{}
	helpFrom *page
}

func newModel(ctx context.Context, tree *command, title string, newCLI func() *cli.Command) *model {
	m := &model{ctx: ctx, title: title, newCLI: newCLI, menu: []menuFrame{{group: tree}},
		line: textinput.New(), multi: textarea.New(), output: viewport.New()}
	m.multi.ShowLineNumbers = false
	m.multi.CharLimit = 0
	m.output.SoftWrap = true
	m.resize(80, 24)
	return m
}

func (m *model) Init() tea.Cmd { return nil }

func (m *model) frame() *menuFrame {
	return &m.menu[len(m.menu)-1]
}

func (m *model) resize(width, height int) {
	m.width, m.height = max(1, width), max(1, height)
	m.line.SetWidth(max(1, m.contentWidth()-4))
	m.multi.SetWidth(max(1, m.contentWidth()-2))
	m.multi.SetHeight(max(1, min(8, height-12)))
	m.output.SetWidth(m.contentWidth())
	m.output.SetHeight(max(1, height-9))
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch event := msg.(type) {
	case tea.WindowSizeMsg:
		m.resize(event.Width, event.Height)
	case outputTick:
		if m.log == event.transcript && m.cancel != nil {
			m.refreshOutput()
			return m, pollOutput(m.log)
		}
	case finished:
		m.refreshOutput()
		m.stopAndWait()
		m.cancel, m.done = nil, nil
		switch {
		case event.cancelled:
			m.status = "Cancelled"
		case event.code != 0:
			m.status = "Failed (exit " + strconv.Itoa(event.code) + ")"
		default:
			m.status = "Completed"
		}
	case tea.KeyPressMsg:
		return m, m.key(event)
	case tea.PasteMsg, tea.PasteStartMsg, tea.PasteEndMsg:
		if m.page == fieldPage {
			return m, m.updateInput(msg)
		}
	default:
		if m.page == fieldPage {
			return m, m.updateInput(msg)
		}
	}
	return m, nil
}

func (m *model) key(event tea.KeyPressMsg) tea.Cmd {
	key := event.String()
	if key == "ctrl+c" {
		if m.cancel != nil {
			m.stop()
			m.status = "Cancelling…"
			return nil
		}
		return tea.Quit
	}
	switch m.page {
	case menuPage:
		return m.menuKey(key)
	case fieldPage:
		return m.fieldKey(event)
	case reviewPage:
		return m.reviewKey(key)
	case outputPage:
		return m.outputKey(event)
	}
	return nil
}

func move(cursor, count int, key string) int {
	switch key {
	case "up", "shift+tab":
		return max(0, cursor-1)
	case "down", "tab":
		return min(count-1, cursor+1)
	case "home":
		return 0
	case "end":
		return count - 1
	}
	return cursor
}

func (m *model) menuKey(key string) tea.Cmd {
	frame := m.frame()
	switch key {
	case "esc":
		if len(m.menu) == 1 {
			return tea.Quit
		}
		m.menu = m.menu[:len(m.menu)-1]
	case "?":
		return m.help(frame.group.path)
	case "enter", "right":
		if len(frame.group.children) == 0 {
			return nil
		}
		selected := frame.group.children[frame.cursor]
		if len(selected.children) > 0 {
			m.menu = append(m.menu, menuFrame{group: selected})
			return nil
		}
		m.command, m.values = selected, make([]value, len(selected.fields))
		m.problem, m.editing = "", false
		if len(selected.fields) == 0 {
			return m.run(selected.path, "")
		}
		return m.nextRequired(0)
	default:
		frame.cursor = move(frame.cursor, len(frame.group.children), key)
	}
	return nil
}

func (m *model) nextRequired(start int) tea.Cmd {
	for index := start; index < len(m.command.fields); index++ {
		if m.command.fields[index].required && m.command.visible(index, m.values) {
			return m.openField(index, false)
		}
	}
	m.page, m.cursor = reviewPage, 0
	return nil
}

func (m *model) openField(index int, editing bool) tea.Cmd {
	m.page, m.field, m.editing, m.problem, m.cursor = fieldPage, index, editing, "", 0
	f, v := m.command.fields[index], m.values[index]
	switch f.kind {
	case boolFlag:
		if v.set {
			m.cursor = 2
			if v.text == "true" {
				m.cursor = 1
			}
		}
	case stdin:
		m.multi.SetValue(v.text)
		return m.multi.Focus()
	default:
		m.line.Placeholder = f.defaultValue
		m.line.EchoMode = textinput.EchoNormal
		if f.secret {
			m.line.EchoMode = textinput.EchoPassword
		}
		m.line.SetValue(v.text)
		m.line.CursorEnd()
		return m.line.Focus()
	}
	return nil
}

func (m *model) updateInput(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	switch m.command.fields[m.field].kind {
	case stdin:
		m.multi, cmd = m.multi.Update(msg)
	case boolFlag:
	default:
		m.line, cmd = m.line.Update(msg)
	}
	return cmd
}

func (m *model) currentValue() value {
	switch m.command.fields[m.field].kind {
	case boolFlag:
		if m.cursor > 0 {
			return value{text: strconv.FormatBool(m.cursor == 1), set: true}
		}
		return value{}
	case stdin:
		return value{text: m.multi.Value(), set: m.multi.Value() != ""}
	default:
		text := m.line.Value()
		return value{text: text, set: text != ""}
	}
}

func (m *model) fieldKey(event tea.KeyPressMsg) tea.Cmd {
	f := m.command.fields[m.field]
	key := event.String()
	switch {
	case key == "esc":
		m.problem = ""
		m.values[m.field] = m.currentValue()
		if !m.editing {
			for index := m.field - 1; index >= 0; index-- {
				if m.command.fields[index].required {
					return m.openField(index, false)
				}
			}
			m.page = menuPage
		} else {
			m.page, m.cursor = reviewPage, 0
		}
		return nil
	case key == "ctrl+u" && !f.required:
		m.values[m.field] = value{}
		m.page, m.cursor = reviewPage, 0
		return nil
	case key == "enter" && f.kind != stdin || key == "ctrl+d" && f.kind == stdin:
		v := m.currentValue()
		if f.required && (!v.set || v.text == "") {
			m.problem = f.label + " is required"
			return nil
		}
		if f.kind == intFlag && v.set {
			if _, err := strconv.ParseInt(v.text, 0, strconv.IntSize); err != nil {
				m.problem = "Enter an integer"
				return nil
			}
		}
		if !v.set && (f.kind == textFlag && key == "enter") {
			v.set = true
		}
		m.values[m.field], m.problem = v, ""
		if m.editing {
			if f.name == "file" && v.text == "-" && m.field+1 < len(m.values) &&
				m.command.fields[m.field+1].kind == stdin && !m.values[m.field+1].set {
				return m.openField(m.field+1, true)
			}
			m.page, m.cursor = reviewPage, 0
			return nil
		}
		return m.nextRequired(m.field + 1)
	case f.kind == boolFlag:
		m.cursor = move(m.cursor, 3, key)
		return nil
	default:
		m.problem = ""
		return m.updateInput(event)
	}
}

func (m *model) reviewFields() []int {
	var fields []int
	for index := range m.values {
		if m.command.visible(index, m.values) {
			fields = append(fields, index)
		}
	}
	return fields
}

func (m *model) reviewKey(key string) tea.Cmd {
	fields := m.reviewFields()
	switch key {
	case "esc":
		m.page, m.problem = menuPage, ""
	case "?":
		return m.help(m.command.path)
	case "enter":
		if m.cursor > 0 {
			return m.openField(fields[m.cursor-1], true)
		}
		args, input, err := m.command.invocation(m.values)
		if err != nil {
			m.problem = err.Error()
			return nil
		}
		return m.run(args, input)
	default:
		m.cursor = move(m.cursor, len(fields)+1, key)
	}
	return nil
}

func (m *model) help(path []string) tea.Cmd {
	current := m.page
	m.helpFrom = &current
	return m.run(append(append([]string(nil), path...), "--help"), "")
}

func (m *model) outputKey(event tea.KeyPressMsg) tea.Cmd {
	if m.cancel == nil {
		switch event.String() {
		case "esc":
			if m.helpFrom != nil {
				m.page, m.helpFrom = *m.helpFrom, nil
			} else {
				m.page = menuPage
			}
			return nil
		case "enter":
			if m.helpFrom == nil && len(m.values) > 0 {
				m.page, m.cursor = reviewPage, 0
			} else if m.helpFrom == nil {
				m.page = menuPage
			}
			return nil
		}
	}
	var cmd tea.Cmd
	m.output, cmd = m.output.Update(event)
	return cmd
}

func (m *model) run(args []string, input string) tea.Cmd {
	ctx, cancel := context.WithCancel(m.ctx)
	log := &transcript{}
	done := make(chan struct{})
	result := make(chan finished, 1)
	m.page, m.status, m.log, m.cancel, m.done = outputPage, "Running…", log, cancel, done
	m.revision = 0
	m.output.SetContent("")
	m.output.GotoTop()
	go func() {
		defer close(done)
		result <- execute(ctx, m.newCLI(), args, input, log)
	}()
	return tea.Batch(func() tea.Msg { return <-result }, pollOutput(log))
}

func (m *model) refreshOutput() {
	if text, revision := m.log.snapshot(m.revision); revision != m.revision {
		atBottom := m.output.AtBottom()
		m.output.SetContent(strings.ReplaceAll(text, "\t", "    "))
		if atBottom {
			m.output.GotoBottom()
		}
		m.revision = revision
	}
}

func pollOutput(log *transcript) tea.Cmd {
	return tea.Tick(50*time.Millisecond, func(time.Time) tea.Msg { return outputTick{log} })
}

func (m *model) stop() {
	if m.cancel != nil {
		m.cancel()
	}
}

func (m *model) stopAndWait() {
	m.stop()
	if m.done != nil {
		<-m.done
	}
}
