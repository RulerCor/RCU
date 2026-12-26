package rcu

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

type child struct {
	proc    *os.Process
	started time.Time
	done    chan struct{}
	err     error // read only after done is closed
}

func (p *child) alive() bool {
	if p == nil {
		return false
	}
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

type logWriter struct {
	mu   sync.Mutex
	name string
}

func (w *logWriter) Write(b []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if st, e := os.Lstat(w.name); e == nil {
		if !st.Mode().IsRegular() {
			return 0, errors.New("invalid log file")
		}
		if st.Size()+int64(len(b)) > 2<<20 {
			if e := replaceFile(w.name, w.name+".1"); e != nil {
				return 0, e
			}
		}
	}
	f, e := os.OpenFile(w.name, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if e != nil {
		return 0, e
	}
	n, e := f.Write(b)
	f.Close()
	return n, e
}

func envFor(i Installation, home string) []string {
	// A module has its own configuration. Do not pass the operator's API tokens,
	// agent sockets, proxy credentials or RCU session settings to its process.
	allowed := map[string]bool{}
	for _, key := range strings.Fields("PATH SystemRoot SystemDrive windir USERPROFILE USERNAME HOMEDRIVE HOMEPATH LOCALAPPDATA APPDATA ProgramData ProgramFiles ProgramFiles(x86) CommonProgramFiles PUBLIC TEMP TMP TMPDIR USER HOME LANG LANGUAGE LC_ALL TZ DISPLAY WAYLAND_DISPLAY XAUTHORITY XDG_RUNTIME_DIR XDG_DATA_DIRS XDG_CURRENT_DESKTOP DBUS_SESSION_BUS_ADDRESS SSL_CERT_FILE SSL_CERT_DIR") {
		allowed[strings.ToUpper(key)] = true
	}
	env := []string{}
	for _, s := range os.Environ() {
		k, _, _ := strings.Cut(s, "=")
		if allowed[strings.ToUpper(k)] {
			env = append(env, s)
		}
	}
	if i.Module == "rcremote" && runtime.GOOS == "linux" {
		env = append(env, "XDG_DATA_HOME="+i.data(home), "XDG_CONFIG_HOME="+i.data(home))
	}
	return env
}

func makeCmd(ctx context.Context, home string, i Installation, args ...string) *exec.Cmd {
	var cmd *exec.Cmd
	if ctx != nil {
		cmd = exec.CommandContext(ctx, i.binary(home), args...)
	} else {
		cmd = exec.Command(i.binary(home), args...)
	}
	cmd.Env = envFor(i, home)
	cmd.Dir = i.data(home)
	cmd.WaitDelay = 2 * time.Second
	writer := &logWriter{name: filepath.Join(home, "logs", i.ID+".log")}
	cmd.Stdout = writer
	cmd.Stderr = writer
	return cmd
}
func runTool(ctx context.Context, home string, i Installation, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := makeCmd(ctx, home, i, args...)
	Hide(cmd)
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("native command failed (%s), check logs/%s.log on the host: %w", args[0], i.ID, err)
	}
	return nil
}
func startChild(ctx context.Context, home string, i Installation) (*child, error) {
	if err := i.verify(home); err != nil {
		return nil, err
	}
	if err := reserveData(home, i); err != nil {
		return nil, err
	}
	l := i.command()
	if err := checkPorts(l); err != nil {
		return nil, err
	}
	if err := prepareWorkspace(ctx, home, i); err != nil {
		return nil, err
	}
	if len(l.check) > 0 {
		if err := runTool(ctx, home, i, l.check...); err != nil {
			return nil, err
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	cmd := makeCmd(nil, home, i, l.args...)
	releaseLaunch, err := authorizeLaunch(cmd, i.Release.Driver)
	if err != nil {
		return nil, err
	}
	success := false
	defer func() {
		if !success {
			releaseLaunch()
		}
	}()
	p := &child{started: time.Now(), done: make(chan struct{})}
	started := make(chan error, 1)
	go func() {
		// Linux parent death signalling is tied to the creating OS thread.
		if runtime.GOOS == "linux" {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
		}
		release, e := startManaged(cmd)
		if e != nil {
			started <- e
			return
		}
		p.proc = cmd.Process
		started <- nil
		p.err = cmd.Wait()
		release()
		close(p.done)
	}()
	if e := <-started; e != nil {
		return nil, e
	}
	defer func() {
		if !success {
			stopChild(home, i, p)
		}
	}()
	timeout := time.NewTimer(12 * time.Second)
	defer timeout.Stop()
	poll := time.NewTicker(120 * time.Millisecond)
	defer poll.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-p.done:
			return nil, fmt.Errorf("process exited during startup, check logs/%s.log", i.ID)
		case <-timeout.C:
			return nil, fmt.Errorf("readiness check failed, check logs/%s.log", i.ID)
		case <-poll.C:
			if l.health == "" && time.Since(p.started) < 650*time.Millisecond {
				continue
			}
			if l.probe(ctx) && p.alive() {
				success = true
				return p, nil
			}
		}
	}
}

func stopChild(home string, i Installation, p *child) error {
	if !p.alive() {
		return nil
	}
	if i.Module == "rcfrp" && i.verify(home) == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		cmd := makeCmd(ctx, home, i, "-quit")
		Hide(cmd)
		cmd.Stdout = io.Discard
		cmd.Stderr = io.Discard
		_ = cmd.Run()
		cancel()
		if waitChild(p, 1200*time.Millisecond) {
			return nil
		}
	}
	if !p.alive() {
		return nil
	}
	if interrupt(p.proc) == nil && waitChild(p, 4*time.Second) {
		return nil
	}
	if err := p.proc.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) && p.alive() {
		return err
	}
	if !waitChild(p, 4*time.Second) {
		return errors.New("timed out waiting for the managed process to exit")
	}
	return nil
}
func waitChild(p *child, t time.Duration) bool {
	timer := time.NewTimer(t)
	defer timer.Stop()
	select {
	case <-p.done:
		return true
	case <-timer.C:
		return false
	}
}
