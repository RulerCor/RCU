//go:build windows

package rcu

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// RCRemote Setup owns the machine installation. Use its 64-bit registration
// only. A system installation is never adopted as a supervised child.
func machineDesktop() (string, string) {
	const key = `Software\Microsoft\Windows\CurrentVersion\Uninstall\{01A24BC1-9389-71B4-AD44-5708DBE4B0CE}_is1`
	k, e := registry.OpenKey(registry.LOCAL_MACHINE, key, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if e != nil {
		return "", ""
	}
	defer k.Close()
	dir, _, e := k.GetStringValue("InstallLocation")
	if e != nil || !filepath.IsAbs(dir) || len(filepath.VolumeName(dir)) != 2 || strings.Contains(dir[2:], ":") || strings.Contains(dir, "..") || filepath.Dir(filepath.Clean(dir)) == filepath.Clean(dir) {
		return "", ""
	}
	path := filepath.Join(dir, "rcr.exe")
	v, _, e := k.GetStringValue("DisplayVersion")
	if e != nil || !verRE.MatchString("v"+v) || safeFile(path) != nil {
		return "", ""
	}
	return path, "v" + v
}

func checkPrivate(home string) error {
	// Constrain only a dedicated, new home. Never rewrite permissions on
	// arbitrary existing user directories.
	marker := filepath.Join(home, ".rcu-home")
	sid, e := windows.GetCurrentProcessToken().GetTokenUser()
	if e != nil {
		return e
	}
	user := sid.User.Sid.String()
	if raw, e := readSmall(marker); e == nil {
		if string(raw) != user {
			return errors.New("this RCU home belongs to a different Windows account")
		}
		return nil
	} else if !os.IsNotExist(e) {
		return e
	}
	entries, e := os.ReadDir(home)
	if e != nil {
		return e
	}
	if len(entries) > 0 {
		return errors.New("choose an empty directory for a new RCU home")
	}
	sd, e := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;" + user + ")")
	if e != nil {
		return e
	}
	acl, _, e := sd.DACL()
	if e != nil {
		return e
	}
	e = windows.SetNamedSecurityInfo(home, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
	if e != nil {
		return fmt.Errorf("protect RCU home (use NTFS): %w", e)
	}
	return atomicFile(marker, []byte(user))
}
func replaceFile(from, to string) error {
	a, e := windows.UTF16PtrFromString(from)
	if e != nil {
		return e
	}
	b, e := windows.UTF16PtrFromString(to)
	if e != nil {
		return e
	}
	for n := 0; n < 8; n++ {
		e = windows.MoveFileEx(a, b, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
		if !errors.Is(e, windows.ERROR_SHARING_VIOLATION) && !errors.Is(e, windows.ERROR_ACCESS_DENIED) {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	return e
}
func lockFile(f *os.File) error {
	return windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})
}
func OpenLocal(value string) error {
	file, e := windows.UTF16PtrFromString(value)
	if e != nil {
		return e
	}
	return windows.ShellExecute(0, nil, file, nil, nil, windows.SW_SHOWNORMAL)
}
func Hide(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }
func Detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_NEW_CONSOLE}
}
func startManaged(cmd *exec.Cmd) (func(), error) {
	job, e := windows.CreateJobObject(nil, nil)
	if e != nil {
		return nil, e
	}
	release := func() { windows.CloseHandle(job) }
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, e = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); e != nil {
		release()
		return nil, e
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
	if e = cmd.Start(); e != nil {
		release()
		return nil, e
	}
	proc, e := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if e == nil {
		e = windows.AssignProcessToJobObject(job, proc)
		windows.CloseHandle(proc)
	}
	if e != nil {
		cmd.Process.Kill()
		cmd.Wait()
		release()
		return nil, fmt.Errorf("cannot supervise this process: %w", e)
	}
	return release, nil
}
func interrupt(p *os.Process) error {
	return windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(p.Pid))
}
