package rcu

import "syscall"

func protectChild(attr *syscall.SysProcAttr) { attr.Pdeathsig = syscall.SIGKILL }
