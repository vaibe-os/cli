package tui

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
	"github.com/urfave/cli/v3"
)

func Main(ctx context.Context, cmd *cli.Command, newCLI func() *cli.Command) error {
	if cmd.NArg() != 0 {
		return errors.New("usage: vaibe tui")
	}
	input, inputOK := cmd.Reader.(*os.File)
	output, outputOK := cmd.Writer.(*os.File)
	if !inputOK || !outputOK || !term.IsTerminal(input.Fd()) || !term.IsTerminal(output.Fd()) {
		return errors.New("vaibe tui requires an interactive terminal")
	}
	directory, err := os.Getwd()
	if err != nil {
		return err
	}
	load := func(relayOverride string) (*command, string, error) {
		tree, err := catalog(newCLI(), nil)
		if err != nil {
			return nil, "", err
		}
		menu, title := workspaceMenu(tree, directory, relayOverride)
		return setupMenu(menu, directory, relayOverride), clean(title), nil
	}
	relayOverride := cmd.String("state-dir")
	if cmd.IsSet("state-dir") && relayOverride == "" {
		return errors.New("--state-dir must not be empty")
	}
	tree, title, err := load(relayOverride)
	if err != nil {
		return err
	}
	worker := newModel(ctx, tree, title, newCLI)
	worker.directory = directory
	worker.reload = load
	worker.relayOverride = relayOverride
	program := tea.NewProgram(worker, tea.WithContext(ctx), tea.WithInput(input), tea.WithOutput(output))
	_, err = program.Run()
	worker.stopAndWait()
	if ctx.Err() != nil && errors.Is(err, tea.ErrProgramKilled) {
		return nil
	}
	return err
}

type finished struct {
	code      int
	cancelled bool
	err       error
}

func execute(ctx context.Context, app *cli.Command, args []string, input string, output io.Writer) finished {
	app.Reader = strings.NewReader(input)
	app.Writer, app.ErrWriter = output, output
	app.ExitErrHandler = func(context.Context, *cli.Command, error) {}
	err := app.Run(ctx, args)
	if ctx.Err() != nil {
		return finished{cancelled: true}
	}
	if err == nil {
		return finished{}
	}
	if err.Error() != "" {
		_, _ = io.WriteString(output, err.Error()+"\n")
	}
	var coded cli.ExitCoder
	if errors.As(err, &coded) {
		return finished{code: coded.ExitCode(), err: err}
	}
	return finished{code: 1, err: err}
}

const outputLimit = 2 << 20

type transcript struct {
	mu        sync.Mutex
	raw       []byte
	revision  uint64
	truncated bool
}

// Write keeps the most recent output without blocking a command on rendering.
func (t *transcript) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(p) >= outputLimit {
		t.raw = append(t.raw[:0], p[len(p)-outputLimit:]...)
		t.truncated = true
	} else {
		if excess := len(t.raw) + len(p) - outputLimit; excess > 0 {
			copy(t.raw, t.raw[excess:])
			t.raw = t.raw[:len(t.raw)-excess]
			t.truncated = true
		}
		t.raw = append(t.raw, p...)
	}
	t.revision++
	return len(p), nil
}

func (t *transcript) snapshot(after uint64) (string, uint64) {
	t.mu.Lock()
	if after == t.revision {
		t.mu.Unlock()
		return "", after
	}
	raw, revision, truncated := string(t.raw), t.revision, t.truncated
	t.mu.Unlock()
	if truncated {
		raw = "[Earlier output omitted]\n" + raw
	}
	return clean(raw), revision
}

func clean(s string) string {
	s = ansi.Strip(strings.ReplaceAll(s, "\r\n", "\n"))
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || (!unicode.IsControl(r) && !unicode.In(r, unicode.Bidi_Control)) {
			return r
		}
		return -1
	}, s)
}
