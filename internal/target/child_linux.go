package target

import "syscall"

// child puts a program into its own group, so that everything it starts can be
// ended with it, also if StayShut itself is killed.
func child() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
}
