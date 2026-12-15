//go:build linux

package sysinfo

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

const swapFilePath = "/swapfile"

// ConfigureSwap creates, resizes, or removes /swapfile safely and persists /etc/fstab.
// sizeMB == 0 removes /swapfile; otherwise sizeMB must be between 512 and 8192.
func ConfigureSwap(sizeMB int) error {
	if sizeMB != 0 && (sizeMB < 512 || sizeMB > 8192) {
		return fmt.Errorf("Swap 大小需为 0（关闭）或 512~8192 MB")
	}

	if sizeMB > 0 {
		var st syscall.Statfs_t
		if err := syscall.Statfs("/", &st); err == nil && st.Bsize > 0 {
			availMB := int((st.Bavail * uint64(st.Bsize)) / (1024 * 1024))
			// Add back existing /swapfile size if we're replacing it
			if fi, err := os.Stat(swapFilePath); err == nil {
				availMB += int(fi.Size() / (1024 * 1024))
			}
			if availMB < sizeMB+1024 {
				return fmt.Errorf("根分区可用磁盘空间不足（当前可用约 %d MB，需预留至少 %d MB）", availMB, sizeMB+1024)
			}
		}
	}

	// Disable existing /swapfile if mounted
	_ = exec.Command("swapoff", swapFilePath).Run()
	_ = os.Remove(swapFilePath)

	if sizeMB == 0 {
		return updateFstabSwap(false)
	}

	// Allocate swapfile (try fallocate first, fallback to dd for filesystems that don't support fallocate swap)
	allocErr := exec.Command("fallocate", "-l", fmt.Sprintf("%dM", sizeMB), swapFilePath).Run()
	if allocErr != nil {
		if out, err := exec.Command("dd", "if=/dev/zero", "of="+swapFilePath, "bs=1M", "count="+strconv.Itoa(sizeMB), "status=none").CombinedOutput(); err != nil {
			return fmt.Errorf("创建 swapfile 失败: %v (%s)", err, strings.TrimSpace(string(out)))
		}
	}
	if err := os.Chmod(swapFilePath, 0o600); err != nil {
		_ = os.Remove(swapFilePath)
		return fmt.Errorf("设置 swapfile 权限失败: %w", err)
	}
	if out, err := exec.Command("mkswap", swapFilePath).CombinedOutput(); err != nil {
		_ = os.Remove(swapFilePath)
		return fmt.Errorf("mkswap 失败: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	if out, err := exec.Command("swapon", swapFilePath).CombinedOutput(); err != nil {
		// Retry with dd if fallocate created holes rejected by swapon (e.g., XFS/Btrfs/ext edge cases)
		_ = os.Remove(swapFilePath)
		if ddOut, ddErr := exec.Command("dd", "if=/dev/zero", "of="+swapFilePath, "bs=1M", "count="+strconv.Itoa(sizeMB), "status=none").CombinedOutput(); ddErr != nil {
			return fmt.Errorf("swapon 失败且 dd 重试失败: %v (%s)", ddErr, strings.TrimSpace(string(ddOut)))
		}
		_ = os.Chmod(swapFilePath, 0o600)
		_ = exec.Command("mkswap", swapFilePath).Run()
		if out2, err2 := exec.Command("swapon", swapFilePath).CombinedOutput(); err2 != nil {
			_ = os.Remove(swapFilePath)
			return fmt.Errorf("启用 Swap 失败（部分虚拟化容器可能不支持 Swap）: %v (%s)", err2, strings.TrimSpace(string(out2)+string(out)))
		}
	}

	_ = exec.Command("sysctl", "-w", "vm.swappiness=10").Run()
	_ = os.WriteFile("/etc/sysctl.d/99-ypanel-swap.conf", []byte("vm.swappiness=10\n"), 0o644)
	return updateFstabSwap(true)
}

func updateFstabSwap(enable bool) error {
	b, err := os.ReadFile("/etc/fstab")
	if err != nil {
		return nil // non-fatal in stripped containers
	}
	lines := strings.Split(string(b), "\n")
	kept := make([]string, 0, len(lines)+1)
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, swapFilePath+" ") || strings.HasPrefix(trim, swapFilePath+"\t") {
			continue
		}
		kept = append(kept, line)
	}
	if enable {
		kept = append(kept, swapFilePath+" none swap sw 0 0")
	}
	out := strings.TrimRight(strings.Join(kept, "\n"), "\n") + "\n"
	return os.WriteFile("/etc/fstab", []byte(out), 0o644)
}
