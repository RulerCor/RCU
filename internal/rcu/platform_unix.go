//go:build linux || darwin

package rcu

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"

	"golang.org/x/sys/unix"
)

func checkPrivate(home string) error {
	st, e := os.Stat(home)
	if e != nil {
		return e
	}
	if uint32(os.Geteuid()) != st.Sys().(*syscall.Stat_t).Uid {
		return errors.New("RCU home must belong to the current user")
	}
	marker := filepath.Join(home, ".rcu-home")
	if _, e := readSmall(marker); os.IsNotExist(e) {
		entries, e := os.ReadDir(home)
		if e != nil {
			return e
		}
		if len(entries) > 0 {
			return errors.New("choose an empty directory for a new RCU home")
		}
		if e = os.Chmod(home, 0700); e != nil {
			return e
		}
		return atomicFile(marker, []byte("rcu/v1\n"))
	} else if e != nil {
		return e
	}
	if st.Mode().Perm()&0077 != 0 {
		return errors.New("RCU home must be private (chmod 700)")
	}
	return nil
}
func replaceFile(from, to string) error {
	if err := os.Rename(from, to); err != nil {
		return err
	}
	dir, e := os.Open(filepath.Dir(to))
	if e != nil {
		return e
	}
	defer dir.Close()
	return dir.Sync()
}
func lockFile(f *os.File) error { return unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) }
func OpenLocal(value string) error {
	exe := "xdg-open"
	if runtime.GOOS == "darwin" {
		exe = "open"
	}
	cmd := exec.Command(exe, value)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
func machineDesktop() (string, string) { return "", "" }
func Hide(cmd *exec.Cmd)               {}
func Detach(cmd *exec.Cmd)             { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }
func interrupt(p *os.Process) error    { return p.Signal(os.Interrupt) }
func startManaged(cmd *exec.Cmd) (func(), error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	protectChild(cmd.SysProcAttr)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return func() {}, nil
}
