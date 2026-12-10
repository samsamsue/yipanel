//go:build linux

package api

import (
	"fmt"
	"os/exec"
	"strings"
	"syscall"
)

// scheduleSelfRestart restarts ypanel.service outside its own cgroup and rolls back execPath.prev on failure.
// Returns (true, nil) if systemd restart was scheduled, or (false, nil) if running outside systemd.
func scheduleSelfRestart(execPath string) (bool, error) {
	if _, err := exec.LookPath("systemctl"); err != nil {
		return false, nil
	}
	out, err := exec.Command("systemctl", "is-active", "ypanel").CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "active" {
		return false, nil
	}

	prevPath := execPath + ".prev"
	shellCmd := fmt.Sprintf(
		"sleep 1 && systemctl restart ypanel; sleep 2; "+
			"if ! systemctl is-active --quiet ypanel && [ -f %q ]; then "+
			"cp -f %q %q && chmod 0755 %q && systemctl restart ypanel; fi >/tmp/ypanel-upgrade.log 2>&1",
		prevPath, prevPath, execPath, execPath,
	)

	if sr, err := exec.LookPath("systemd-run"); err == nil {
		cmd := exec.Command(sr, "--unit=ypanel-upgrade", "--collect", "--description=YiPanel Self Upgrade", "/bin/bash", "-c", shellCmd)
		if err := cmd.Run(); err == nil {
			return true, nil
		}
	}

	cmd := exec.Command("/bin/bash", "-c", shellCmd)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return false, err
	}
	return true, nil
}
