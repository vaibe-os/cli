package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"vaibe-os/cli/internal/adapters/repository"
	"vaibe-os/cli/internal/app/network"
	"vaibe-os/cli/internal/entity"
	"vaibe-os/cli/internal/usecase/harness"
	"vaibe-os/cli/internal/usecase/packagesource"
)

type pickerKind uint8

const (
	noPicker pickerKind = iota
	availableHarnesses
	configuredHarnesses
	packageSources
	relayOffices
	teamMembers
	teamTargets
	networkPeers
	peerMembers
	inboxMessages
	messageSenders
	messageVisibility
	messagePackages
	messageTypes
	messageVersions
	localProjects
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

func (m *model) lookupOptions(ctx context.Context, kind pickerKind, params map[string]string) ([]option, error) {
	switch kind {
	case packageSources:
		var result []option
		for _, pkg := range packagesource.OfficialPackages() {
			result = append(result, option{text: pkg.Name})
		}
		return result, nil
	case guardFormats:
		return namedOptions("text", "json"), nil
	case messageVisibility:
		return namedOptions(entity.TeamGeneral, entity.TeamAssigned, entity.TeamPrivate), nil
	case payloadInput:
		return []option{{text: "-", detail: "Enter payload via stdin"}}, nil
	case relayOffices:
		args := []string{"relay", "office", "list"}
		if dir := params["--state-dir"]; dir != "" {
			args = append(args, "--state-dir="+dir)
		}
		var offices []repository.RelayOffice
		if err := m.readChoices(ctx, args, &offices); err != nil {
			return nil, err
		}
		var result []option
		for _, office := range offices {
			result = append(result, option{text: office.Name})
		}
		return result, nil
	}

	repo := repository.Instances{}
	root, err := repo.Find(m.directory)
	if err != nil {
		return nil, err
	}
	switch kind {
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
	case localProjects:
		names, err := network.ReviewProjects(root)
		return namedOptions(names...), err
	case messagePackages, messageTypes, messageVersions:
		registered, err := repository.LoadMessageTypes(root)
		if err != nil {
			return nil, err
		}
		return registeredOptions(kind, registered.List(), params), nil
	case teamMembers, teamTargets, networkPeers, peerMembers, inboxMessages, messageSenders:
		// Looking at options in the wizard should not initialize a network.
		cfg, err := repo.Network(root)
		if err != nil || cfg == nil || cfg.ID == "" {
			return nil, err
		}
		return m.networkOptions(ctx, kind, params)
	}
	return nil, nil
}

func registeredOptions(kind pickerKind, registered []repository.RegisteredType, params map[string]string) []option {
	var result []option
	seen := map[string]bool{}
	for _, entry := range registered {
		var opt option
		switch kind {
		case messagePackages:
			opt.text = entry.Package
		case messageTypes:
			if entry.Package != params["--package"] {
				continue
			}
			opt = option{text: entry.Name, detail: entry.Summary,
				updates: map[string]string{"--version": strconv.Itoa(entry.Version)}}
		case messageVersions:
			if entry.Package != params["--package"] || entry.Name != params["--type"] {
				continue
			}
			opt = option{text: strconv.Itoa(entry.Version), detail: entry.Summary}
		}
		if !seen[opt.text] {
			result = append(result, opt)
			seen[opt.text] = true
		}
	}
	return result
}

func (m *model) networkOptions(ctx context.Context, kind pickerKind, params map[string]string) ([]option, error) {
	var result []option
	switch kind {
	case teamMembers, teamTargets:
		var raw json.RawMessage
		if err := m.readChoices(ctx, []string{"team", "members"}, &raw); err != nil {
			return nil, err
		}
		var directory struct {
			Members []entity.TeamMember
			Devices []entity.TeamDevice
		}
		if bytes.HasPrefix(raw, []byte("[")) {
			if err := json.Unmarshal(raw, &directory.Members); err != nil {
				return nil, err
			}
		} else if err := json.Unmarshal(raw, &directory); err != nil {
			return nil, err
		}
		names := make(map[string]string, len(directory.Members))
		for _, member := range directory.Members {
			names[member.ID] = member.Name
			opt := option{text: member.ID, detail: member.Name}
			if kind == teamTargets {
				opt.updates = map[string]string{"--device": ""}
			}
			result = append(result, opt)
		}
		if kind == teamTargets {
			for _, device := range directory.Devices {
				result = append(result, option{text: device.ID, detail: "Device / " + names[device.MemberID],
					updates: map[string]string{"--device": "true"}})
			}
		}
	case networkPeers, peerMembers:
		var peers map[string]struct {
			Name    string
			Members []entity.TeamMember
		}
		if err := m.readChoices(ctx, []string{"network", "peers"}, &peers); err != nil {
			return nil, err
		}
		if kind == peerMembers {
			for _, member := range peers[params["<peer-id>"]].Members {
				result = append(result, option{text: member.ID, detail: member.Name})
			}
		} else {
			for _, id := range slices.Sorted(maps.Keys(peers)) {
				result = append(result, option{text: id, detail: peers[id].Name})
			}
			slices.SortStableFunc(result, func(a, b option) int { return strings.Compare(a.detail, b.detail) })
		}
	case inboxMessages, messageSenders:
		var inbox []struct {
			ID     string             `json:"message_id"`
			Sender string             `json:"sender"`
			State  string             `json:"status"`
			Type   entity.MessageType `json:"message_type"`
		}
		if err := m.readChoices(ctx, []string{"message", "inbox"}, &inbox); err != nil {
			return nil, err
		}
		for _, msg := range inbox {
			if kind == messageSenders {
				if msg.ID == params["<message-id>"] {
					result = append(result, option{text: msg.Sender})
				}
			} else {
				result = append(result, option{text: msg.ID, detail: strings.Join([]string{msg.Type.Name, msg.State, msg.Sender}, " / "),
					updates: map[string]string{"--sender": msg.Sender}})
			}
		}
	}
	return result, nil
}

func (m *model) readChoices(ctx context.Context, args []string, out any) error {
	var output bytes.Buffer
	if result := execute(ctx, m.newCLI(), append([]string{"vaibe"}, args...), "", &output); result.cancelled {
		return ctx.Err()
	} else if result.code != 0 {
		return errors.New(strings.TrimSpace(output.String()))
	}
	if err := json.Unmarshal(output.Bytes(), out); err != nil {
		return fmt.Errorf("read %s: %w", strings.Join(args, " "), err)
	}
	return nil
}

type optionsLoaded struct {
	request int
	options []option
	err     error
}

func (m *model) loadOptions(f field) tea.Cmd {
	m.options, m.loadingOptions, m.optionError = nil, true, ""
	request := m.optionRequest
	params := make(map[string]string, len(m.values))
	for i, field := range m.command.fields {
		params[field.label] = field.implicit
		if m.values[i].set {
			params[field.label] = m.values[i].text
		}
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 5*time.Second)
		defer cancel()
		options, err := m.lookupOptions(ctx, f.picker, params)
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
		case relayOffices:
			label = "Without an office"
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
	changed := opt.text != m.values[m.field].text
	for i, other := range m.command.fields {
		reset := changed && (f.picker == messagePackages && (other.picker == messageTypes || other.picker == messageVersions) ||
			f.picker == networkPeers && other.picker == peerMembers ||
			f.picker == messageVisibility && (opt.text == entity.TeamGeneral || opt.text == "") && other.picker == peerMembers)
		if reset {
			m.values[i] = value{}
		}
		if text, ok := opt.updates[other.label]; ok && (other.picker != messageVersions || changed) {
			m.values[i] = value{text: text, set: text != ""}
		}
	}
	return m.completeField(f, value{text: opt.text, set: opt.text != ""})
}
