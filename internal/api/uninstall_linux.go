//go:build linux

package api

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

func scheduleSelfUninstall(dataDir, mode string) error {
	script := filepath.Join(dataDir, "uninstall.sh")
	if _, err := os.Stat(script); err != nil {
		return fmt.Errorf("未找到卸载脚本 %s（请确认是通过 install.sh 安装的）", script)
	}
	flag := "--keep"
	if mode == "purge" {
		flag = "--purge"
	}
	shellCmd := fmt.Sprintf("sleep 2 && /bin/bash %q %s -y >/tmp/ypanel-uninstall.log 2>&1", script, flag)

	// Prefer systemd-run so the uninstall runs in its own transient unit outside ypanel.service cgroup.
	if sr, err := exec.LookPath("systemd-run"); err == nil {
		cmd := exec.Command(sr, "--unit=ypanel-uninstall", "--collect", "--description=YiPanel Self Uninstall", "/bin/bash", "-c", shellCmd)
		if err := cmd.Run(); err == nil {
			return nil
		}
	}

	// Fallback: detached session
	cmd := exec.Command("/bin/bash", "-c", shellCmd)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}
