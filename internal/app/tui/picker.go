package tui

import (
	"maps"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"vaibe-os/cli/internal/adapters/repository"
	"vaibe-os/cli/internal/usecase/harness"
)

type pickerKind uint8

const (
	noPicker pickerKind = iota
	availableHarnesses
	configuredHarnesses
	packageSources
	inboxMessages
	messageSenders
	guardFormats
	payloadInput
)

type option struct {
	text, detail string
	updates      map[string]string
}

func namedOptions(names ...string) []option {
	result := make([]option, 0, len(names))
	for _, name := range names {
		result = append(result, option{text: name})
	}
	return result
}

func (k pickerKind) customInput() bool { return k == packageSources || k == payloadInput }

func (m *model) lookupOptions(kind pickerKind) ([]option, error) {
	switch kind {
	case guardFormats:
		return namedOptions("text", "json"), nil
	}

	repo := repository.Instances{}
	root, err := repo.Find(m.directory)
	if err != nil {
		return nil, err
	}
	switch kind {
	case packageSources:
		names, err := addablePackageNames(root)
		return namedOptions(names...), err
	case availableHarnesses, configuredHarnesses:
		configured, err := repo.Harnesses(root)
		if err != nil {
			return nil, err
		}
		if kind == configuredHarnesses {
			return namedOptions(slices.Sorted(maps.Keys(configured))...), nil
		}
		var result []option
		for _, name := range harness.Available() {
			if !configured[name].Enabled {
				result = append(result, option{text: name})
			}
		}
		return result, nil
	}
	return nil, nil
}

type optionsLoaded struct {
	request int
	options []option
	err     error
}

func (m *model) loadOptions(f field) tea.Cmd {
	m.options, m.loadingOptions, m.optionError = nil, true, ""
	request := m.optionRequest
	return func() tea.Msg {

		options, err := m.lookupOptions(f.picker)
		return optionsLoaded{request, options, err}
	}
}

func (m *model) pickerOptions(f field) []option {
	var options []option
	if !f.required {
		label := "Use default"
		switch f.picker {
		case packageSources:
			label = "Install declared dependencies"

		}
		options = append(options, option{detail: label})
	}
	return append(options, m.options...)
}

func (m *model) selectCurrentOption() {
	f := m.command.fields[m.field]
	current := m.values[m.field]
	if !current.set {
		return
	}
	options := m.pickerOptions(f)
	for i, opt := range options {
		if opt.text == current.text && (opt.updates["--sender"] == "" || opt.updates["--sender"] == m.fieldText("--sender")) {
			m.cursor = i
			return
		}
	}
	if f.picker.customInput() {
		m.cursor = len(options)
	}
}

func (m *model) fieldText(label string) string {
	for i, f := range m.command.fields {
		if f.label == label {
			return m.values[i].text
		}
	}
	return ""
}

func (m *model) pickerKey(event tea.KeyPressMsg, f field) tea.Cmd {
	key := event.String()
	if m.custom {
		switch key {
		case "esc":
			m.custom = false
		case "enter":
			text := strings.TrimSpace(m.line.Value())
			if text != "" {
				return m.completeField(f, value{text: text, set: true})
			}
		default:
			return m.updateInput(event)
		}
		return nil
	}
	if key == "esc" {
		return m.backFromField()
	}
	if m.loadingOptions {
		return nil
	}
	options := m.pickerOptions(f)
	count := len(options)
	if f.picker.customInput() {
		count++
	}
	if count == 0 {
		return nil
	}
	if key != "enter" {
		m.cursor = move(m.cursor, count, key)
		return nil
	}
	if m.cursor == len(options) {
		m.custom = true
		m.line.Placeholder, m.line.EchoMode = "", textinput.EchoNormal
		m.line.SetValue(m.values[m.field].text)
		m.line.CursorEnd()
		return m.line.Focus()
	}
	opt := options[m.cursor]
	for i, other := range m.command.fields {
		if text, ok := opt.updates[other.label]; ok {
			m.values[i] = value{text: text, set: text != ""}
		}
	}
	return m.completeField(f, value{text: opt.text, set: opt.text != ""})
}
