package sysinfo

import (
	"os"
	"runtime"
)

type TopProcess struct {
	PID        int     `json:"pid"`
	Name       string  `json:"name"`
	Cmd        string  `json:"cmd,omitempty"`
	MemMB      float64 `json:"mem_mb"`
	MemPercent float64 `json:"mem_percent"`
}

type Metrics struct {
	Hostname      string       `json:"hostname"`
	OS            string       `json:"os"`
	Arch          string       `json:"arch"`
	CPUs          int          `json:"cpus"`
	CPUPercent    float64      `json:"cpu_percent"`
	MemTotalMB    uint64       `json:"mem_total_mb"`
	MemUsedMB     uint64       `json:"mem_used_mb"`
	MemPercent    float64      `json:"mem_percent"`
	SwapTotalMB   uint64       `json:"swap_total_mb"`
	SwapUsedMB    uint64       `json:"swap_used_mb"`
	SwapPercent   float64      `json:"swap_percent"`
	DiskPath      string       `json:"disk_path"`
	DiskTotalGB   float64      `json:"disk_total_gb"`
	DiskUsedGB    float64      `json:"disk_used_gb"`
	DiskPercent   float64      `json:"disk_percent"`
	Load1         float64      `json:"load1"`
	Load5         float64      `json:"load5"`
	Load15        float64      `json:"load15"`
	UptimeSeconds uint64       `json:"uptime_seconds"`
	NetRxKBps     float64      `json:"net_rx_kbps"`
	NetTxKBps     float64      `json:"net_tx_kbps"`
	NetRxTotalMB  float64      `json:"net_rx_total_mb"`
	NetTxTotalMB  float64      `json:"net_tx_total_mb"`
	TopProcesses  []TopProcess `json:"top_processes,omitempty"`
	Supported     bool         `json:"supported"`
}

func baseMetrics(diskPath string) Metrics {
	host, _ := os.Hostname()
	return Metrics{
		Hostname: host,
		OS:       runtime.GOOS,
		Arch:     runtime.GOARCH,
		CPUs:     runtime.NumCPU(),
		DiskPath: diskPath,
	}
}
