package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"vaibe-os/cli/internal/app/installpackage"
	"vaibe-os/cli/internal/app/network"
)

type taskMenuContent struct {
	entries []*command
	notes   []string
}

type taskMenuLoaded struct {
	request int
	menu    taskMenuContent
	err     error
}

func (m *model) loadTaskMenu(group *command) tea.Cmd {
	if group.load == nil {
		return nil
	}
	m.menuRequest++
	request := m.menuRequest
	frame := m.frame()
	frame.loading, frame.content = true, taskMenuContent{}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 5*time.Second)
		defer cancel()
		content, err := group.load(ctx)
		return taskMenuLoaded{request, content, err}
	}
}

type taskStep struct {
	label, summary string
	args           []string
	link           bool
	changeListen   bool
}

type taskRun struct {
	label       string
	steps       []taskStep
	next        int
	relayReady  bool
	relayState  string
	editAddress bool
	portInUse   bool
}

func (m *model) startTask(label string, steps ...taskStep) tea.Cmd {
	m.taskRun = &taskRun{label: label, steps: slices.Clone(steps)}
	return m.runTaskStep()
}

func (m *model) runTaskStep() tea.Cmd {
	run := m.taskRun
	step := run.steps[run.next]
	run.portInUse = false
	return m.run(step.args, "")
}

func (m *model) finishTaskStep(result finished) tea.Cmd {
	run := m.taskRun
	step := run.steps[run.next]
	if result.cancelled {
		m.status = "Cancelled"
		return nil
	}
	if result.code != 0 {
		var generationFailure *installpackage.HarnessInstallError
		if errors.As(result.err, &generationFailure) {
			run.steps = append(run.steps, harnessGeneration())
			run.next++
			m.setOutputHeight()
			m.status = "Could not regenerate harness files"
			return nil
		}
		var addressInUse *network.ListenAddressInUseError
		run.portInUse = errors.As(result.err, &addressInUse)
		m.status = "Could not " + step.label
		return nil
	}
	if m.relayInit {
		run.relayReady, run.relayState = true, m.relayState
	}
	run.next++
	if run.next < len(run.steps) {
		return m.runTaskStep()
	}
	m.status = "Completed"
	if step.summary != "" {
		m.output.SetContent(step.summary)
		m.output.GotoTop()
	} else if step.link {
		m.output.GotoTop()
	}
	return nil
}

func (m *model) taskOutputKey(event tea.KeyPressMsg) tea.Cmd {
	if m.cancel != nil {
		var cmd tea.Cmd
		m.output, cmd = m.output.Update(event)
		return cmd
	}
	run := m.taskRun
	completed := run.next == len(run.steps)
	switch event.String() {
	case "c":
		if link := m.taskLink(); link != "" {
			return tea.SetClipboard(link)
		}
	case "r":
		if !completed {
			return m.runTaskStep()
		}
	case "a":
		if m.canChangeListen() {
			return m.editTaskListen()
		}
	case "esc":
		return m.leaveTask()
	case "enter":
		if completed {
			return m.leaveTask()
		}
	}
	var cmd tea.Cmd
	m.output, cmd = m.output.Update(event)
	return cmd
}

func (m *model) taskLink() string {
	run := m.taskRun
	if run.next != len(run.steps) || !run.steps[run.next-1].link {
		return ""
	}
	raw, _ := m.log.snapshot(0)
	for line := range strings.SplitSeq(raw, "\n") {
		if strings.HasPrefix(line, "vaibe://") {
			return line
		}
	}
	return ""
}

func (m *model) canChangeListen() bool {
	run := m.taskRun
	if run.next >= len(run.steps) || !run.steps[run.next].changeListen || m.cancel != nil {
		return false
	}
	return run.portInUse
}

func (m *model) editTaskListen() tea.Cmd {
	run := m.taskRun
	run.editAddress = true
	form := taskForm("Choose another address", "", []field{{
		label: "Listen address", usage: "Enter a host and an unused port, such as 127.0.0.1:8436.", required: true,
	}}, func(m *model) tea.Cmd {
		run.editAddress = false
		step := &run.steps[run.next]
		step.args = slices.DeleteFunc(slices.Clone(step.args), func(arg string) bool { return strings.HasPrefix(arg, "--listen=") })
		step.args = append(step.args, "--listen="+strings.TrimSpace(m.values[0].text))
		return m.runTaskStep()
	})
	return m.openTask(form)
}

func (m *model) leaveTask() tea.Cmd {
	run := m.taskRun
	m.taskRun, m.problem, m.page = nil, "", menuPage
	if run.relayReady {
		m.relayInit, m.relayState = true, run.relayState
		m.refreshWorkspace()
	}
	return m.loadTaskMenu(m.frame().group)
}

func taskForm(title, description string, fields []field, action func(*model) tea.Cmd) *command {
	return &command{name: title, usage: description, fields: fields, action: action}
}

func taskAction(title, description string, steps ...taskStep) *command {
	return taskForm(title, description, nil, func(m *model) tea.Cmd { return m.startTask(title, steps...) })
}

func (m *model) openTask(task *command) tea.Cmd {
	m.command, m.values = task, make([]value, len(task.fields))
	m.problem, m.editing = "", false
	return m.nextQuestion(0)
}
