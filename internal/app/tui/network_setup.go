package tui

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"vaibe-os/cli/internal/adapters/repository"
	"vaibe-os/cli/internal/app/network"
)

func networkMenu(root string) *command {
	return dynamicGroup("Network", "Connect this instance to other instances", func(ctx context.Context) (taskMenuContent, error) {
		state, err := network.InspectConnections(ctx, root)
		if err != nil {
			return taskMenuContent{}, err
		}
		var content taskMenuContent
		switch {
		case state.Managed:
			content.notes = append(content.notes, "Connections are managed by the team server.")
		case state.Running:
			content.notes = append(content.notes, "Network is running.")
		case state.Initialized:
			content.notes = append(content.notes, "Network is stopped.")
		default:
			content.notes = append(content.notes, "Network is not set up yet.")
		}
		content.entries = append(content.entries, connectedInstances(root))
		if state.Managed {
			return content, nil
		}
		content.entries = append(content.entries, networkInvitation(true, false, false), networkInvitation(false, false, false))
		if state.Running {
			content.entries = append(content.entries, taskAction("Stop network", "", taskStep{
				label: "stop the network", args: []string{"vaibe", "network", "stop"}, summary: "Network stopped.",
			}))
		} else {
			content.entries = append(content.entries, taskAction("Start network", "", networkStart("")))
		}
		custom := []*command{networkInvitation(true, true, !state.Running), networkInvitation(false, true, !state.Running)}
		if !state.Running {
			custom = append(custom, taskForm("Start network", "", []field{listenField()}, func(m *model) tea.Cmd {
				return m.startTask("Start network", networkStart(strings.TrimSpace(m.values[0].text)))
			}))
		}
		content.entries = append(content.entries, taskGroup("Customize connection", "Choose listen and reachable addresses", custom...))
		return content, nil
	})
}

func connectedInstances(root string) *command {
	return dynamicGroup("Connected instances", "", func(ctx context.Context) (taskMenuContent, error) {
		state, err := network.InspectConnections(ctx, root)
		if err != nil {
			return taskMenuContent{}, err
		}
		var peers []string
		for _, id := range slices.Sorted(maps.Keys(state.Peers)) {
			peer := state.Peers[id]
			name := peer.Name
			if name == "" {
				name = id
			}
			route := "Direct"
			if peer.ViaRelay {
				route = "Via relay"
			}
			peers = append(peers, name+"  ·  "+route)
		}
		if len(peers) == 0 {
			peers = []string{"No connected instances yet."}
		}
		return taskMenuContent{notes: peers}, nil
	})
}

func listenField() field {
	return field{label: "Listen address", usage: "Enter a host and port, or press Enter to use the current setting.", prompt: true}
}

func networkStart(listen string) taskStep {
	args := []string{"vaibe", "network", "start"}
	if listen != "" {
		args = append(args, "--listen="+listen)
	}
	return taskStep{label: "start the network", args: args, summary: "Network is running.", changeListen: true}
}

func networkInvitation(join, customize, setListen bool) *command {
	title, description := "Invite another instance", "Create a direct connection link"
	var fields []field
	if join {
		title, description = "Connect with an invitation", "Paste a direct or relay invitation link"
		fields = append(fields, field{label: "Invitation link", usage: "Paste the link you received.", required: true, secret: true})
	}
	if setListen {
		fields = append(fields, listenField())
	}
	if customize {
		fields = append(fields, field{
			label: "Reachable HTTPS address", usage: "For direct connections. Press Enter to use the listen address.", prompt: true,
		})
	}
	return taskForm(title, description, fields, func(m *model) tea.Cmd {
		var listen, endpoint string
		if setListen {
			listen = strings.TrimSpace(m.values[len(m.values)-2].text)
		}
		if customize {
			endpoint = strings.TrimSpace(m.values[len(m.values)-1].text)
		}
		action := "invite"
		if join {
			action = "join"
		}
		args := []string{"vaibe", "network", action}
		start := networkStart(listen)
		if !join {
			if endpoint != "" {
				args = append(args, "--endpoint="+endpoint)
			}
			return m.startTask(title, start, taskStep{label: "create an invitation", args: args, link: true})
		}
		link := strings.TrimSpace(m.values[0].text)
		relay, err := network.IsRelayInvitation(link)
		if err != nil {
			focus := m.openField(0, false)
			m.problem = err.Error()
			return focus
		}
		if !relay && endpoint != "" {
			args = append(args, "--endpoint="+endpoint)
		}
		joinStep := taskStep{label: "connect using the invitation", args: append(args, "--", link), summary: "Instance connected."}
		if relay {
			start.summary = "Instance connected through the relay. The network is running."
			return m.startTask(title, joinStep, start)
		}
		return m.startTask(title, start, joinStep)
	})
}

func relaySetup(dir string) *command {
	const title = "Set up a relay"
	return taskGroup(title, "Connect multiple instances through one relay",
		taskAction("This computer", "Use the default local address",
			relayStep(dir, "init", "initialize the relay", ""), relayStart(dir)),
		taskForm("Other computers", "Set an address reachable from the network", []field{
			{label: "Listen address", usage: "Enter the interface and port the relay should bind to.", defaultValue: "0.0.0.0:8434", prompt: true},
			{label: "Reachable HTTPS address", usage: "Enter the address other instances will use, such as https://relay.example:8434.", required: true},
		}, func(m *model) tea.Cmd {
			listen, endpoint := strings.TrimSpace(m.values[0].text), strings.TrimSpace(m.values[1].text)
			if listen == "" {
				listen = "0.0.0.0:8434"
			}
			return m.startTask(title, relayStep(dir, "init", "initialize the relay", "", "--listen="+listen, "--endpoint="+endpoint), relayStart(dir))
		}),
	)
}

func relayStep(dir, subcommand, label, summary string, flags ...string) taskStep {
	return taskStep{label: label, summary: summary, args: append([]string{"vaibe", "relay", subcommand, "--state-dir=" + dir}, flags...)}
}

func relayStart(dir string) taskStep {
	return relayStep(dir, "start", "start the relay", "Relay is running.")
}

func relayStatusMenu(paths repository.RelayPaths) *command {
	dir := paths.State
	return dynamicGroup("Relay status", "Check, start or stop this relay", func(ctx context.Context) (taskMenuContent, error) {
		state, err := network.InspectRelay(ctx, paths)
		if err != nil {
			return taskMenuContent{}, err
		}
		switch {
		case state.Running:
			return taskMenuContent{entries: []*command{taskAction("Stop relay", "", relayStep(dir, "stop", "stop the relay", "Relay stopped."))},
				notes: []string{"Running at " + state.Endpoint}}, nil
		case state.Initialized:
			return taskMenuContent{entries: []*command{taskAction("Start relay", "", relayStart(dir))},
				notes: []string{"Stopped  ·  " + state.Endpoint}}, nil
		default:
			return taskMenuContent{entries: relaySetup(dir).children, notes: []string{"Relay is not initialized."}}, nil
		}
	})
}

func relayInvitationsMenu(dir string) *command {
	return dynamicGroup("Invitations", "Create a link for an instance", func(ctx context.Context) (taskMenuContent, error) {
		offices, restricted, err := repository.InspectRelayOffices(ctx, dir)
		if err != nil {
			return taskMenuContent{}, err
		}
		if !restricted {
			step := relayStep(dir, "invite", "create an invitation", "")
			step.link = true
			return taskMenuContent{entries: []*command{taskAction("Create invitation", "Use the shared relay space", step)}}, nil
		}
		var content taskMenuContent
		for _, office := range offices {
			step := relayStep(dir, "invite", "create an invitation", "", "--office="+office.Name)
			step.link = true
			content.entries = append(content.entries, taskAction(office.Name, officeMembers(office), step))
		}
		if len(content.entries) == 0 {
			content.notes = []string{"Create an office before inviting an instance."}
		}
		return content, nil
	})
}

func relayOfficesMenu(dir string) *command {
	return dynamicGroup("Offices", "Manage which instances can communicate", func(ctx context.Context) (taskMenuContent, error) {
		offices, restricted, err := repository.InspectRelayOffices(ctx, dir)
		if err != nil {
			return taskMenuContent{}, err
		}
		add := taskForm("Create an office", "", []field{{
			label: "Office name", usage: "Use lowercase letters, digits and hyphens.", required: true,
		}}, func(m *model) tea.Cmd {
			return m.startTask("Create an office", officeStep(dir, "add", strings.TrimSpace(m.values[0].text)))
		})
		content := taskMenuContent{entries: []*command{add}}
		if !restricted {
			content.notes = []string{"Creating the first office limits communication to instances that share an office."}
		} else if len(offices) == 0 {
			content.notes = []string{"No offices. Add one to allow relay connections."}
		}
		for _, office := range offices {
			item := taskAction(office.Name, officeMembers(office)+" / Enter to remove", officeStep(dir, "remove", office.Name))
			item.confirm = fmt.Sprintf("Remove %s (%s)? Its invitation links will be revoked.", office.Name, officeMembers(office))
			content.entries = append(content.entries, item)
		}
		return content, nil
	})
}

func officeStep(dir, action, name string) taskStep {
	label := "create the office"
	if action == "remove" {
		label = "remove the office"
	}
	return taskStep{label: label, args: []string{"vaibe", "relay", "office", action, "--state-dir=" + dir, "--", name}}
}

func officeMembers(office repository.RelayOffice) string {
	if office.Members == 1 {
		return "1 member"
	}
	return fmt.Sprintf("%d members", office.Members)
}
