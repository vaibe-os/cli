package tui

import (
	"strings"
	"testing"
)

func TestReviewBeforeCreation(t *testing.T) {
	m := newModel(t.Context(), &command{}, "Example", nil)
	m.resize(44, 30)
	m.openTask(instanceSetup())
	m.values[0] = value{text: "work", set: true}
	m.values[2] = value{items: []string{"codex"}, set: true}
	m.values[3] = value{items: []string{"project-management"}, set: true}
	if m.nextQuestion(4) != nil || m.page != reviewPage || m.taskRun != nil {
		t.Fatal("creation started before review")
	}
	for _, text := range []string{"codex", "project-management", "Create instance"} {
		if !strings.Contains(m.View().Content, text) {
			t.Fatal(m.View().Content)
		}
	}
	m.cursor = 4
	m.reviewKey("enter")
	if m.field != 3 || !m.editing {
		t.Fatal("cannot revise package choice")
	}
	m.backFromField()
	m.reviewKey("esc")
	if m.page != menuPage || m.taskRun != nil {
		t.Fatal("cancel failed")
	}
}
