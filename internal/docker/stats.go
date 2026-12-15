package docker

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"sync"
	"time"
)

// ContainerStats holds real-time CPU, memory, and network usage for a running container.
type ContainerStats struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	CPUPercent float64 `json:"cpu_percent"`
	MemUsedMB  float64 `json:"mem_used_mb"`
	MemLimitMB float64 `json:"mem_limit_mb"`
	MemPercent float64 `json:"mem_percent"`
	NetRxMB    float64 `json:"net_rx_mb"`
	NetTxMB    float64 `json:"net_tx_mb"`
	PIDs       int64   `json:"pids"`
}

type dockerRawStats struct {
	CPUStats struct {
		CPUUsage struct {
			TotalUsage  uint64   `json:"total_usage"`
			PercpuUsage []uint64 `json:"percpu_usage"`
		} `json:"cpu_usage"`
		SystemCPUUsage uint64 `json:"system_cpu_usage"`
		OnlineCPUs     uint32 `json:"online_cpus"`
	} `json:"cpu_stats"`
	PreCPUStats struct {
		CPUUsage struct {
			TotalUsage uint64 `json:"total_usage"`
		} `json:"cpu_usage"`
		SystemCPUUsage uint64 `json:"system_cpu_usage"`
	} `json:"precpu_stats"`
	MemoryStats struct {
		Usage uint64            `json:"usage"`
		Limit uint64            `json:"limit"`
		Stats map[string]uint64 `json:"stats"`
	} `json:"memory_stats"`
	Networks map[string]struct {
		RxBytes uint64 `json:"rx_bytes"`
		TxBytes uint64 `json:"tx_bytes"`
	} `json:"networks"`
	PidsStats struct {
		Current int64 `json:"current"`
	} `json:"pids_stats"`
}

// GetAllContainerStats fetches live resource metrics concurrently for all running containers.
func (c *Client) GetAllContainerStats(ctx context.Context) (map[string]ContainerStats, error) {
	containers, err := c.ListContainers(ctx)
	if err != nil {
		return nil, err
	}
	running := make([]ContainerSummary, 0, len(containers))
	for _, ct := range containers {
		if ct.State == "running" {
			running = append(running, ct)
		}
	}
	res := make(map[string]ContainerStats, len(running))
	if len(running) == 0 {
		return res, nil
	}

	ctx2, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	var (
		mu  sync.Mutex
		wg  sync.WaitGroup
		sem = make(chan struct{}, 8)
	)
	for _, ct := range running {
		ct := ct
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			st, ok := c.fetchSingleStats(ctx2, ct)
			if ok {
				mu.Lock()
				res[ct.ID] = st
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return res, nil
}

func (c *Client) fetchSingleStats(ctx context.Context, ct ContainerSummary) (ContainerStats, bool) {
	code, data, err := c.do(ctx, http.MethodGet, "/containers/"+ct.ID+"/stats?stream=false", nil)
	if err != nil || code != http.StatusOK {
		return ContainerStats{}, false
	}
	var raw dockerRawStats
	if err := json.Unmarshal(data, &raw); err != nil {
		return ContainerStats{}, false
	}

	// CPU % (standard Docker CLI calculation)
	cpuDelta := float64(0)
	if raw.CPUStats.CPUUsage.TotalUsage > raw.PreCPUStats.CPUUsage.TotalUsage {
		cpuDelta = float64(raw.CPUStats.CPUUsage.TotalUsage - raw.PreCPUStats.CPUUsage.TotalUsage)
	}
	sysDelta := float64(0)
	if raw.CPUStats.SystemCPUUsage > raw.PreCPUStats.SystemCPUUsage {
		sysDelta = float64(raw.CPUStats.SystemCPUUsage - raw.PreCPUStats.SystemCPUUsage)
	}
	cpus := float64(raw.CPUStats.OnlineCPUs)
	if cpus == 0 {
		cpus = float64(len(raw.CPUStats.CPUUsage.PercpuUsage))
	}
	if cpus == 0 {
		cpus = 1
	}
	cpuPct := 0.0
	if sysDelta > 0 && cpuDelta > 0 {
		cpuPct = (cpuDelta / sysDelta) * cpus * 100.0
	}

	// Memory usage (subtract page cache: cgroup v2 inactive_file or cgroup v1 cache)
	cache := raw.MemoryStats.Stats["inactive_file"]
	if cache == 0 {
		cache = raw.MemoryStats.Stats["cache"]
	}
	memBytes := uint64(0)
	if raw.MemoryStats.Usage > cache {
		memBytes = raw.MemoryStats.Usage - cache
	} else {
		memBytes = raw.MemoryStats.Usage
	}
	memUsedMB := float64(memBytes) / (1024 * 1024)
	memLimitMB := float64(raw.MemoryStats.Limit) / (1024 * 1024)
	memPct := 0.0
	if raw.MemoryStats.Limit > 0 {
		memPct = (float64(memBytes) / float64(raw.MemoryStats.Limit)) * 100.0
	}

	var rx, tx uint64
	for _, nw := range raw.Networks {
		rx += nw.RxBytes
		tx += nw.TxBytes
	}

	return ContainerStats{
		ID:         ct.ID,
		Name:       ct.Name,
		CPUPercent: math.Round(cpuPct*10) / 10,
		MemUsedMB:  math.Round(memUsedMB*10) / 10,
		MemLimitMB: math.Round(memLimitMB*10) / 10,
		MemPercent: math.Round(memPct*10) / 10,
		NetRxMB:    math.Round(float64(rx)/(1024*1024)*10) / 10,
		NetTxMB:    math.Round(float64(tx)/(1024*1024)*10) / 10,
		PIDs:       raw.PidsStats.Current,
	}, true
}
