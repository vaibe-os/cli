//go:build !unix && !windows

package network

import "os/exec"

func detach(*exec.Cmd) {}
