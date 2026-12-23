package tui

import (
	"context"
	"slices"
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
	group   *command
	cursor  int
	loading bool
	content taskMenuContent
}

func (frame *menuFrame) entries() []*command {
	if frame.group.load != nil {
		return frame.content.entries
	}
	return frame.group.children
}

type outputTick struct{ transcript *transcript }

type model struct {
	ctx           context.Context
	newCLI        func() *cli.Command
	directory     string
	title         string
	menu          []menuFrame
	menuRequest   int
	page          page
	width         int
	height        int
	reload        func(string) (*command, string, error)
	relayOverride string
	relayInit     bool
	relayState    string

	command *command
	values  []value
	field   int
	editing bool
	custom  bool
	cursor  int
	problem string
	line    textinput.Model
	multi   textarea.Model

	options        []option
	optionRequest  int
	loadingOptions bool
	optionError    string

	output   viewport.Model
	log      *transcript
	revision uint64
	status   string
	cancel   context.CancelFunc
	done     <-chan struct{}
	helpFrom *page
	taskRun  *taskRun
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
	m.multi.SetHeight(max(1, min(8, m.bodyHeight()-6)))
	m.output.SetWidth(m.contentWidth())
	m.setOutputHeight()
}

func (m *model) setOutputHeight() {
	padding := 2
	if m.taskRun != nil && len(m.taskRun.steps) > 1 {
		padding++
	}
	m.output.SetHeight(max(1, m.bodyHeight()-padding))
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch event := msg.(type) {
	case tea.WindowSizeMsg:
		m.resize(event.Width, event.Height)
	case taskMenuLoaded:
		if frame := m.frame(); m.page == menuPage && frame.loading && event.request == m.menuRequest {
			frame.loading, frame.content = false, event.menu
			if event.err != nil {
				frame.content.notes = append(frame.content.notes, event.err.Error())
			}
			frame.cursor = min(frame.cursor, max(0, frame.optionCount()-1))
		}
	case optionsLoaded:
		if m.page == fieldPage && event.request == m.optionRequest {
			m.options, m.loadingOptions, m.cursor = event.options, false, 0
			if event.err != nil {
				m.optionError = singleLine(event.err.Error())
			}
			m.selectCurrentOption()
		}
	case outputTick:
		if m.log == event.transcript && m.cancel != nil {
			m.refreshOutput()
			return m, pollOutput(m.log)
		}
	case finished:
		m.refreshOutput()
		m.stopAndWait()
		m.cancel, m.done = nil, nil
		if m.taskRun != nil {
			return m, m.finishTaskStep(event)
		}
		switch {
		case event.cancelled:
			m.status = "Cancelled"
		case event.code != 0:
			m.status = "Failed (exit " + strconv.Itoa(event.code) + ")"
		default:
			m.status = "Completed"
			m.refreshWorkspace()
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
	if !m.editingText() && quitKey(event.Key()) {
		m.stop()
		return tea.Quit
	}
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

func (m *model) editingText() bool {
	if m.page != fieldPage {
		return false
	}
	f := m.command.fields[m.field]
	if f.picker != noPicker {
		return m.custom
	}
	switch f.kind {
	case boolFlag:
		return false
	case listFlag:
		return m.custom
	default:
		return true
	}
}

func quitKey(key tea.Key) bool {
	if key.Mod & ^(tea.ModShift|tea.ModCapsLock|tea.ModNumLock) != 0 {
		return false
	}
	switch key.Code {
	case 'q', 'Q', 'й', 'Й':
		return true
	}
	return key.BaseCode == 'q'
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
	entries := frame.entries()
	switch key {
	case "esc":
		if len(m.menu) == 1 {
			return tea.Quit
		}
		m.menu = m.menu[:len(m.menu)-1]
		return m.loadTaskMenu(m.frame().group)
	case "?":
		if len(entries) > 0 && len(entries[frame.cursor].path) > 0 && frame.group.heading == "" {
			return m.help(entries[frame.cursor].path)
		}
		return nil
	case "r":
		return m.loadTaskMenu(frame.group)
	case "enter", "right":
		if len(entries) == 0 {
			return nil
		}
		selected := entries[frame.cursor]
		if len(selected.children) > 0 || selected.load != nil {
			m.menu = append(m.menu, menuFrame{group: selected})
			return m.loadTaskMenu(selected)
		}
		if selected.action != nil {
			return m.openTask(selected)
		}
		m.command, m.values = selected, make([]value, len(selected.fields))
		m.problem, m.editing = "", false
		if len(selected.fields) == 0 {
			return m.run(selected.path, "")
		}
		return m.nextQuestion(0)
	default:
		if count := frame.optionCount(); count > 0 {
			frame.cursor = move(frame.cursor, count, key)
		}
	}
	return nil
}

func (frame *menuFrame) optionCount() int {
	if entries := frame.entries(); len(entries) > 0 {
		return len(entries)
	}
	return len(frame.content.notes)
}

func (m *model) nextQuestion(start int) tea.Cmd {
	for index := start; index < len(m.command.fields); index++ {
		f := m.command.fields[index]
		if (f.required || f.prompt || f.kind == listFlag) && m.command.visible(index, m.values) {
			return m.openField(index, false)
		}
	}
	if m.command.action != nil && m.command.confirm == "" {
		return m.command.action(m)
	}
	m.page, m.cursor = reviewPage, 0
	return nil
}

func (m *model) openField(index int, editing bool) tea.Cmd {
	m.page, m.field, m.editing, m.problem, m.cursor, m.custom = fieldPage, index, editing, "", 0, false
	m.optionRequest++
	f, v := m.command.fields[index], m.values[index]
	if f.picker != noPicker {
		return m.loadOptions(f)
	}
	switch f.kind {
	case listFlag:
		return nil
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
	f := m.command.fields[m.field]
	if f.picker != noPicker && !m.custom {
		return nil
	}
	switch f.kind {
	case stdin:
		m.multi, cmd = m.multi.Update(msg)
	case listFlag:
		if m.custom {
			m.line, cmd = m.line.Update(msg)
		}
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
	if f.picker != noPicker {
		return m.pickerKey(event, f)
	}
	if f.kind == listFlag {
		return m.listKey(event, f)
	}
	key := event.String()
	switch {
	case key == "esc":
		m.problem = ""
		m.values[m.field] = m.currentValue()
		return m.backFromField()
	case key == "ctrl+u" && !f.required:
		return m.completeField(f, value{})
	case key == "enter" && f.kind != stdin || key == "ctrl+d" && f.kind == stdin:
		v := m.currentValue()
		if m.command.action != nil {
			v.text = strings.TrimSpace(v.text)
			v.set = v.text != ""
		}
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
		return m.completeField(f, v)
	case f.kind == boolFlag:
		m.cursor = move(m.cursor, 3, key)
		return nil
	default:
		m.problem = ""
		return m.updateInput(event)
	}
}

func (m *model) completeField(f field, v value) tea.Cmd {
	if previous := m.values[m.field]; f.name == "state-dir" && (previous.text != v.text || previous.set != v.set) {
		for i, field := range m.command.fields {
			if field.picker == relayOffices {
				m.values[i] = value{}
			}
		}
	}
	m.values[m.field], m.problem = v, ""
	if f.name == "file" && v.text == "-" && m.field+1 < len(m.values) &&
		m.command.fields[m.field+1].kind == stdin && !m.values[m.field+1].set {
		return m.openField(m.field+1, m.editing)
	}
	if m.editing {
		m.page, m.cursor = reviewPage, 0
		return nil
	}
	return m.nextQuestion(m.field + 1)
}

func (m *model) backFromField() tea.Cmd {
	m.problem = ""
	if m.taskRun != nil && m.taskRun.editAddress {
		m.taskRun.editAddress, m.page = false, outputPage
		return nil
	}
	if m.editing {
		m.page, m.cursor = reviewPage, 0
		return nil
	}
	for index := m.field - 1; index >= 0; index-- {
		f := m.command.fields[index]
		if (f.required || f.prompt || f.kind == listFlag || f.kind == stdin) && m.command.visible(index, m.values) {
			return m.openField(index, false)
		}
	}
	m.page = menuPage
	return nil
}

func (m *model) listChoices(f field) []string {
	choices := slices.Clone(f.choices)
	for _, selected := range m.values[m.field].items {
		if !slices.Contains(choices, selected) {
			choices = append(choices, selected)
		}
	}
	return choices
}

func (m *model) listKey(event tea.KeyPressMsg, f field) tea.Cmd {
	key := event.String()
	selected := &m.values[m.field]
	if m.custom {
		switch key {
		case "esc":
			m.custom = false
		case "enter":
			source := strings.TrimSpace(m.line.Value())
			if source != "" && !slices.Contains(selected.items, source) {
				selected.items = append(selected.items, source)
				selected.set = true
			}
			m.custom, m.cursor = false, 0
		default:
			return m.updateInput(event)
		}
		return nil
	}

	choices := m.listChoices(f)
	count := 1 + len(choices)
	if f.name == "package" {
		count++
	}
	switch key {
	case "esc":
		return m.backFromField()
	case "enter", "space":
		switch {
		case m.cursor == 0:
			if key == "space" {
				return nil
			}
			if m.editing {
				m.page, m.cursor = reviewPage, 0
				return nil
			}
			return m.nextQuestion(m.field + 1)
		case m.cursor > len(choices):
			m.custom = true
			m.line.Placeholder, m.line.EchoMode = "", textinput.EchoNormal
			m.line.SetValue("")
			return m.line.Focus()
		default:
			option := choices[m.cursor-1]
			if index := slices.Index(selected.items, option); index >= 0 {
				selected.items = slices.Delete(selected.items, index, index+1)
			} else {
				selected.items = append(selected.items, option)
			}
			selected.set = len(selected.items) != 0
			m.cursor = min(m.cursor, len(m.listChoices(f)))
		}
	default:
		m.cursor = move(m.cursor, count, key)
	}
	return nil
}

func (m *model) refreshWorkspace() {
	if !m.relayInit || m.reload == nil {
		return
	}
	tree, title, err := m.reload(m.relayState)
	if err != nil {
		m.status = err.Error()
		return
	}
	m.relayOverride = m.relayState
	m.title, m.menu = title, []menuFrame{{group: tree}}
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
	if m.command.action != nil {
		switch key {
		case "esc":
			m.page = menuPage
		case "enter":
			if m.cursor == 1 {
				return m.command.action(m)
			}
			m.page = menuPage
		default:
			m.cursor = move(m.cursor, 2, key)
		}
		return nil
	}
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
	if m.taskRun != nil {
		return m.taskOutputKey(event)
	}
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
	m.relayInit = m.helpFrom == nil && len(args) >= 3 && args[1] == "relay" && args[2] == "init"
	if m.relayInit {
		m.relayState = m.relayOverride
		for _, arg := range args[3:] {
			if state, ok := strings.CutPrefix(arg, "--state-dir="); ok {
				m.relayState = state
			}
		}
	}
	ctx, cancel := context.WithCancel(m.ctx)
	log := &transcript{}
	done := make(chan struct{})
	result := make(chan finished, 1)
	m.page, m.status, m.log, m.cancel, m.done = outputPage, "Running…", log, cancel, done
	m.revision = 0
	m.setOutputHeight()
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
