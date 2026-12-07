//go:build !windows

package transport

import "os/exec"

func hideConsoleWindow(*exec.Cmd) {}
