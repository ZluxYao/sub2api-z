//go:build !linux

package reauthruntimez

import "os/exec"

func configureProcess(_ *exec.Cmd) {}
