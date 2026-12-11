//go:build !windows

package desktop

import (
	"os/exec"
	"runtime"
)

func OpenBrowser(url string) error {
	command := "xdg-open"
	if runtime.GOOS == "darwin" {
		command = "open"
	}
	return exec.Command(command, url).Run()
}
