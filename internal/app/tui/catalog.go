package tui

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/usecase/harness"
	"vaibe-os/cli/internal/usecase/packagesource"
)

type fieldKind uint8

const (
	argument fieldKind = iota
	textFlag
	intFlag
	boolFlag
	listFlag
	stdin
)

type field struct {
	name, label, usage, defaultValue string
	kind                             fieldKind
	required, secret                 bool
	implicit                         string
	choices                          []string
	picker                           pickerKind
	prompt                           bool
}

type command struct {
	name, usage string
	path        []string
	children    []*command
	fields      []field
	action      func(*model) tea.Cmd
	load        func(context.Context) (taskMenuContent, error)
	heading     string
	confirm     string
}

var arguments = regexp.MustCompile(`\[[^ ]+\]|[^ ]+`)

func catalog(definition *cli.Command, parents []string) (*command, error) {
	item := &command{name: definition.Name, usage: definition.Usage}
	item.path = append(append([]string(nil), parents...), item.name)
	for _, sub := range definition.Commands {
		if sub.Hidden || sub.Name == "tui" {
			continue
		}
		child, err := catalog(sub, item.path)
		if err != nil {
			return nil, err
		}
		item.children = append(item.children, child)
	}

	for _, arg := range arguments.FindAllString(definition.ArgsUsage, -1) {
		item.fields = append(item.fields, field{label: arg, kind: argument,
			required: !strings.HasPrefix(arg, "["), secret: arg == "<invitation>"})
	}
	for _, flag := range definition.Flags {
		var f field
		var hidden, hideDefault bool
		switch typed := flag.(type) {
		case *cli.StringFlag:
			f = field{name: typed.Name, usage: typed.Usage, defaultValue: typed.Value, kind: textFlag, required: typed.Required}
			hidden, hideDefault = typed.Hidden, typed.HideDefault
		case *cli.IntFlag:
			f = field{name: typed.Name, usage: typed.Usage, defaultValue: strconv.Itoa(typed.Value), kind: intFlag, required: typed.Required}
			hidden, hideDefault = typed.Hidden, typed.HideDefault
		case *cli.BoolFlag:
			f = field{name: typed.Name, usage: typed.Usage, defaultValue: strconv.FormatBool(typed.Value), kind: boolFlag, required: typed.Required}
			hidden, hideDefault = typed.Hidden, typed.HideDefault
		case *cli.StringSliceFlag:
			f = field{name: typed.Name, usage: typed.Usage, kind: listFlag, required: typed.Required}
			hidden, hideDefault = typed.Hidden, typed.HideDefault
			switch f.name {
			case "harness":
				f.choices = harness.Available()
			case "package":
				for _, pkg := range packagesource.OfficialPackages() {
					f.choices = append(f.choices, pkg.Name)
				}
			}
		default:
			return nil, fmt.Errorf("unsupported flag %v in %s", flag.Names(), strings.Join(item.path, " "))
		}
		if hidden {
			continue
		}
		if hideDefault {
			f.defaultValue = ""
		}
		f.label = "--" + f.name
		f.secret = f.name == "lease"
		item.fields = append(item.fields, f)
		if f.name == "file" && len(item.path) == 3 && item.path[1] == "message" {
			item.fields = append(item.fields, field{label: "stdin", kind: stdin, secret: true})
		}
	}
	item.configurePickers()
	return item, nil
}

func (item *command) configurePickers() {
	var pickers map[string]pickerKind
	switch strings.Join(item.path[1:], " ") {
	case "harness add":
		pickers = map[string]pickerKind{"<harness>": availableHarnesses}
	case "harness del":
		pickers = map[string]pickerKind{"<harness>": configuredHarnesses}
	case "package install":
		pickers = map[string]pickerKind{"[<source>[@<revision>]]": packageSources}
	case "relay office remove":
		pickers = map[string]pickerKind{"<name>": relayOffices}
	case "relay invite":
		pickers = map[string]pickerKind{"--office": relayOffices}
	case "team invite-device", "team publish", "team admin":
		pickers = map[string]pickerKind{"<member-id>": teamMembers}
	case "team revoke":
		pickers = map[string]pickerKind{"<id>": teamTargets}
	case "instance guards":
		pickers = map[string]pickerKind{"--format": guardFormats}
	case "message send":
		pickers = map[string]pickerKind{
			"<peer-id>": networkPeers, "--member": peerMembers, "--visibility": messageVisibility,
			"--package": messagePackages, "--type": messageTypes, "--version": messageVersions, "--file": payloadInput,
		}
	case "message decide":
		pickers = map[string]pickerKind{
			"<message-id>": inboxMessages, "--sender": messageSenders,
			"--package": messagePackages, "--type": messageTypes, "--version": messageVersions, "--file": payloadInput,
		}
	case "message assign":
		pickers = map[string]pickerKind{"<message-id>": inboxMessages, "--sender": messageSenders, "--member": teamMembers}
	case "message claim":
		pickers = map[string]pickerKind{"<message-id>": inboxMessages, "--sender": messageSenders, "--project": localProjects}
	case "message show", "message renew", "message release":
		pickers = map[string]pickerKind{"<message-id>": inboxMessages, "--sender": messageSenders}
	}
	for index := range item.fields {
		f := &item.fields[index]
		f.picker = pickers[f.label]
		f.prompt = f.picker == packageSources || f.picker == relayOffices
		if item.name == "send" && (f.picker == messagePackages || f.picker == messageTypes || f.picker == payloadInput) {
			f.required = true
		}
	}
}

type value struct {
	text  string
	set   bool
	items []string
}

func (item *command) visible(index int, values []value) bool {
	if item.fields[index].kind == stdin {
		input := values[index-1]
		return input.set && input.text == "-"
	}
	return true
}

func (item *command) invocation(values []value) ([]string, string, error) {
	args := append([]string(nil), item.path...)
	var positional []string
	var input string
	for index, f := range item.fields {
		v := values[index]
		if !item.visible(index, values) {
			continue
		}
		if (f.required || f.kind == stdin) && (!v.set || v.text == "") {
			return nil, "", fmt.Errorf("%s is required", f.label)
		}
		if f.kind == listFlag {
			for _, selected := range v.items {
				args = append(args, f.label+"="+selected)
			}
			continue
		}
		if !v.set {
			if f.implicit != "" {
				args = append(args, f.label+"="+f.implicit)
			}
			continue
		}
		switch f.kind {
		case argument:
			positional = append(positional, v.text)
		case stdin:
			input = v.text
		default:
			args = append(args, f.label+"="+v.text)
		}
	}
	if len(positional) > 0 {
		args = append(args, "--")
		args = append(args, positional...)
	}
	return args, input, nil
}
