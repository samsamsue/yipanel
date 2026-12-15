//go:build !linux

package sysinfo

import "fmt"

func ConfigureSwap(sizeMB int) error {
	return fmt.Errorf("仅支持在 Linux 宿主机上配置 Swap 交换分区")
}
