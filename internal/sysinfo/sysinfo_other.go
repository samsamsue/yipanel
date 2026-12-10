//go:build !linux

package sysinfo

func Collect(diskPath string) Metrics {
	return baseMetrics(diskPath)
}
