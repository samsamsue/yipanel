//go:build linux

package sysinfo

import (
	"bufio"
	"math"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func Collect(diskPath string) Metrics {
	if diskPath == "" {
		diskPath = "/"
	}
	m := baseMetrics(diskPath)
	m.Supported = true

	// 1. CPU percent over a fast 120ms delta
	m.CPUPercent = sampleCPUPercent(120 * time.Millisecond)

	// 2. Memory & Swap from /proc/meminfo
	if f, err := os.Open("/proc/meminfo"); err == nil {
		vals := map[string]uint64{}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			fields := strings.Fields(sc.Text())
			if len(fields) >= 2 {
				k := strings.TrimSuffix(fields[0], ":")
				if v, err := strconv.ParseUint(fields[1], 10, 64); err == nil {
					vals[k] = v // kB
				}
			}
		}
		_ = f.Close()

		memTotal := vals["MemTotal"]
		memAvail := vals["MemAvailable"]
		if memAvail == 0 {
			memAvail = vals["MemFree"] + vals["Buffers"] + vals["Cached"]
		}
		if memTotal > 0 {
			used := uint64(0)
			if memTotal > memAvail {
				used = memTotal - memAvail
			}
			m.MemTotalMB = memTotal / 1024
			m.MemUsedMB = used / 1024
			m.MemPercent = round1(float64(used) * 100 / float64(memTotal))
		}

		swapTotal := vals["SwapTotal"]
		swapFree := vals["SwapFree"]
		if swapTotal > 0 {
			sUsed := uint64(0)
			if swapTotal > swapFree {
				sUsed = swapTotal - swapFree
			}
			m.SwapTotalMB = swapTotal / 1024
			m.SwapUsedMB = sUsed / 1024
			m.SwapPercent = round1(float64(sUsed) * 100 / float64(swapTotal))
		}
	}

	// 3. Load average
	if b, err := os.ReadFile("/proc/loadavg"); err == nil {
		fields := strings.Fields(string(b))
		if len(fields) >= 3 {
			m.Load1, _ = strconv.ParseFloat(fields[0], 64)
			m.Load5, _ = strconv.ParseFloat(fields[1], 64)
			m.Load15, _ = strconv.ParseFloat(fields[2], 64)
		}
	}

	// 4. Uptime
	if b, err := os.ReadFile("/proc/uptime"); err == nil {
		fields := strings.Fields(string(b))
		if len(fields) >= 1 {
			if up, err := strconv.ParseFloat(fields[0], 64); err == nil && up > 0 {
				m.UptimeSeconds = uint64(up)
			}
		}
	}

	// 5. Disk usage via statfs
	var st syscall.Statfs_t
	target := diskPath
	if err := syscall.Statfs(target, &st); err != nil {
		target = "/"
		_ = syscall.Statfs(target, &st)
	}
	if st.Blocks > 0 {
		totalBytes := st.Blocks * uint64(st.Bsize)
		availBytes := st.Bavail * uint64(st.Bsize)
		usedBytes := uint64(0)
		if totalBytes > availBytes {
			usedBytes = totalBytes - availBytes
		}
		const gb = 1024.0 * 1024.0 * 1024.0
		m.DiskPath = target
		m.DiskTotalGB = round1(float64(totalBytes) / gb)
		m.DiskUsedGB = round1(float64(usedBytes) / gb)
		m.DiskPercent = round1(float64(usedBytes) * 100 / float64(totalBytes))
	}

	return m
}

func readCPUStat() (idle, total uint64) {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, 0
	}
	firstLine, _, _ := strings.Cut(string(b), "\n")
	fields := strings.Fields(firstLine)
	if len(fields) < 5 || fields[0] != "cpu" {
		return 0, 0
	}
	for i := 1; i < len(fields); i++ {
		v, _ := strconv.ParseUint(fields[i], 10, 64)
		total += v
		if i == 4 || i == 5 { // idle + iowait
			idle += v
		}
	}
	return idle, total
}

func sampleCPUPercent(d time.Duration) float64 {
	idle1, total1 := readCPUStat()
	if total1 == 0 {
		return 0
	}
	time.Sleep(d)
	idle2, total2 := readCPUStat()
	if total2 <= total1 {
		return 0
	}
	dt := float64(total2 - total1)
	di := float64(0)
	if idle2 > idle1 {
		di = float64(idle2 - idle1)
	}
	pct := (dt - di) * 100 / dt
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return round1(pct)
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}
