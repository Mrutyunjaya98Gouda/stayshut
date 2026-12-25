//go:build unix && !linux

package target

import "syscall"

func child() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setpgid: true} }
