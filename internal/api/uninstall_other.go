//go:build !linux

package api

import "errors"

func scheduleSelfUninstall(dataDir, mode string) error {
	return errors.New("面板内一键卸载仅在 Linux 服务器（通过 install.sh 安装）生效；本地开发版直接关闭进程并删除目录即可")
}
