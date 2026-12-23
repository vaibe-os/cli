package network

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/adapters/repository"
)

type daemonState struct {
	Address string `json:"address" yaml:"address"`
	Token   string `json:"token" yaml:"token"`
}

func daemonStatePath(root string) string {
	return filepath.Join(root, repository.NetworkDirectory, "process.yaml")
}

func daemonLogPath(root string) string {
	return filepath.Join(root, repository.NetworkDirectory, "network.log")
}

func Start(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 0 {
		return errors.New("usage: vaibe network start [--foreground]")
	}
	root, err := instanceRoot()
	if err != nil {
		return err
	}
	path, log := daemonStatePath(root), daemonLogPath(root)
	if cmd.String("listen") != "" && controlDaemon(ctx, path, http.MethodGet) == nil {
		return errors.New("stop the network before changing its listen address")
	}
	if _, err := ensureStandaloneNetwork(root, cmd.String("listen")); err != nil {
		return err
	}
	if cmd.Bool("foreground") {
		return runDaemon(ctx, path, func(ctx context.Context, ready func() error) error {
			return runNetwork(ctx, cmd, ready)
		})
	}
	instance, err := openRuntimeAt(root)
	if err != nil {
		return err
	}
	_, err = instance.tlsConfig(cmd)
	instance.store.Close()
	if err != nil {
		return err
	}
	// Serialize parent launch requests until the child reports readiness.
	unlock, err := lockProcess(filepath.Join(filepath.Dir(path), ".process.lock"))
	if err != nil {
		return err
	}
	defer unlock()
	return launchDaemon(ctx, cmd, root, path, log, "Network",
		[]string{"network", "start", "--foreground"}, "listen", "tls-cert", "tls-key", "tls-ca")
}

func launchDaemon(ctx context.Context, cmd *cli.Command, workdir, path, logPath, label string, args []string, flags ...string) error {
	err := controlDaemon(ctx, path, http.MethodGet)
	if err == nil {
		_, err = fmt.Fprintf(cmd.Writer, "%s is already running.\n", label)
		return err
	}
	if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, syscall.ECONNREFUSED) {
		return fmt.Errorf("could not check the existing network process: %w", err)
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	for _, flag := range flags {
		if value := cmd.String(flag); value != "" {
			if flag != "listen" && flag != "endpoint" {
				value, err = filepath.Abs(value)
				if err != nil {
					return err
				}
			}
			args = append(args, "--"+flag, value)
		}
	}
	log, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer log.Close()
	logStart, err := log.Stat()
	if err != nil {
		return err
	}

	child := exec.Command(executable, args...)
	child.Dir = workdir
	child.Stdout, child.Stderr = log, log
	detach(child)
	if err := child.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- child.Wait() }()
	timeout, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()
	ticker := time.NewTicker(60 * time.Millisecond)
	defer ticker.Stop()
	for {
		if controlDaemon(timeout, path, http.MethodGet) == nil {
			_, err = fmt.Fprintf(cmd.Writer, "%s started. Log: %s\n", label, logPath)
			return err
		}
		select {
		case err := <-done:
			failure := fmt.Errorf("process failed to start; see %s: %v", logPath, err)
			if listenAddressInUse(logPath, logStart.Size()) {
				return &ListenAddressInUseError{err: failure}
			}
			return failure
		case <-timeout.Done():
			_ = child.Process.Kill()
			<-done
			return fmt.Errorf("process did not become ready; see %s", logPath)
		case <-ticker.C:
		}
	}
}

// ListenAddressInUseError identifies a port conflict reported by the background process.
type ListenAddressInUseError struct{ err error }

func (e *ListenAddressInUseError) Error() string { return e.err.Error() }
func (e *ListenAddressInUseError) Unwrap() error { return e.err }

func listenAddressInUse(path string, offset int64) bool {
	log, err := os.Open(path)
	if err != nil {
		return false
	}
	defer log.Close()
	st, err := log.Stat()
	if err != nil || st.Size() <= offset {
		return false
	}
	const logTail = 8 << 10
	offset = max(offset, st.Size()-logTail)
	detail, err := io.ReadAll(io.NewSectionReader(log, offset, st.Size()-offset))
	if err != nil {
		return false
	}
	diagnostic := strings.ToLower(string(detail))
	return strings.Contains(diagnostic, "address already in use") ||
		strings.Contains(diagnostic, "only one usage of each socket address")
}

func runDaemon(ctx context.Context, path string, run func(context.Context, func() error) error) error {
	err := controlDaemon(ctx, path, http.MethodGet)
	if err == nil {
		return errors.New("network is already running")
	}
	if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, syscall.ECONNREFUSED) {
		return fmt.Errorf("could not check the existing network process: %w", err)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var state daemonState
	var control *http.Server
	defer func() {
		if control != nil {
			_ = control.Close()
			if current, err := readDaemonState(path); err == nil && current == state {
				_ = os.Remove(path)
			}
		}
	}()
	return run(ctx, func() error {
		listener, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			return err
		}
		state = daemonState{Address: listener.Addr().String(), Token: base64.RawURLEncoding.EncodeToString(randBytes())}
		if err := repository.WriteNetworkState(path, "NetworkProcess", state); err != nil {
			listener.Close()
			return err
		}
		control = &http.Server{ReadHeaderTimeout: 2 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/control" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+state.Token)) != 1 {
				http.NotFound(w, r)
				return
			}
			switch r.Method {
			case http.MethodGet:
				w.WriteHeader(http.StatusNoContent)
			case http.MethodPost:
				w.WriteHeader(http.StatusNoContent)
				_ = http.NewResponseController(w).Flush()
				cancel()
			default:
				w.WriteHeader(http.StatusMethodNotAllowed)
			}
		})}
		go func() { _ = control.Serve(listener) }()
		return nil
	})
}

func Stop(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 0 {
		return errors.New("usage: vaibe network stop")
	}
	root, err := instanceRoot()
	if err != nil {
		return err
	}
	path := daemonStatePath(root)
	if _, err := os.Stat(activeProcessPath(path)); errors.Is(err, os.ErrNotExist) {
		if _, err := ensureStandaloneNetwork(root, ""); err != nil {
			return err
		}
	}
	unlock, err := lockProcess(filepath.Join(filepath.Dir(path), ".process.lock"))
	if err != nil {
		return err
	}
	defer unlock()
	return stopDaemon(ctx, cmd.Writer, path, "Network")
}

func stopDaemon(ctx context.Context, output io.Writer, path, label string) error {
	path = activeProcessPath(path)
	err := controlDaemon(ctx, path, http.MethodPost)
	if errors.Is(err, os.ErrNotExist) {
		_, err = fmt.Fprintf(output, "%s is already stopped.\n", label)
		return err
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		if removeErr := os.Remove(path); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			return removeErr
		}
		_, err = fmt.Fprintf(output, "%s is already stopped.\n", label)
		return err
	}
	if err != nil {
		return fmt.Errorf("could not contact the running network process: %w", err)
	}
	for i := 0; i < 100; i++ {
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			_, err = fmt.Fprintf(output, "%s stopped.\n", label)
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(60 * time.Millisecond):
		}
	}
	return errors.New("network shutdown did not finish")
}

func readDaemonState(path string) (daemonState, error) {
	var state daemonState
	if filepath.Ext(path) == ".json" {
		data, err := os.ReadFile(path)
		if err != nil {
			return state, err
		}
		if err := json.Unmarshal(data, &state); err != nil {
			return state, err
		}
	} else if err := repository.ReadNetworkState(path, "NetworkProcess", &state); err != nil {
		return state, err
	}

	host, _, err := net.SplitHostPort(state.Address)
	if err != nil || host != "127.0.0.1" || !validToken(state.Token) {
		return state, errors.New("invalid local network process state")
	}
	return state, nil
}

func activeProcessPath(path string) string {
	if filepath.Ext(path) == ".yaml" {
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			legacy := strings.TrimSuffix(path, ".yaml") + ".json"
			if _, err := os.Lstat(legacy); err == nil {
				return legacy
			}
		}
	}
	return path
}

func lockProcess(path string) (func(), error) {
	if err := os.Mkdir(path, 0o700); err != nil {
		return nil, fmt.Errorf("lock process lifecycle: %w", err)
	}
	return func() { _ = os.Remove(path) }, nil
}

func controlDaemon(ctx context.Context, path, method string) error {
	state, err := readDaemonState(activeProcessPath(path))
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, method, "http://"+state.Address+"/control", nil)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+state.Token)
	transport := &http.Transport{DisableKeepAlives: true}
	client := &http.Client{Transport: transport, Timeout: 300 * time.Millisecond, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		return fmt.Errorf("local control returned %s", response.Status)
	}
	return nil
}
