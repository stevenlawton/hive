package main

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type hostUsage struct {
	Used  uint64 `json:"used"`
	Total uint64 `json:"total"`
}

type hostStats struct {
	Name  string     `json:"name"`
	CPU   *int       `json:"cpu"`
	Load  float64    `json:"load"`
	Cores int        `json:"cores"`
	Core  []*int     `json:"core"`
	RAM   *hostUsage `json:"ram"`
	GPU   *hostUsage `json:"gpu"`
	Disk  *hostUsage `json:"disk"`
}

type cpuTimes struct{ busy, total uint64 }

var hostSample struct {
	sync.Mutex
	at    time.Time
	cpu   []cpuTimes
	stats hostStats
}

func apiHost(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, sampleHost())
}

func sampleHost() hostStats {
	hostSample.Lock()
	defer hostSample.Unlock()
	if time.Since(hostSample.at) < 2*time.Second {
		return hostSample.stats
	}
	if hostSample.at.IsZero() {
		hostSample.cpu = readCPUTimes()
		time.Sleep(200 * time.Millisecond)
	}
	s := hostStats{}
	s.Name, _ = os.Hostname()
	now := readCPUTimes()
	for i, t := range now {
		var pct *int
		if i < len(hostSample.cpu) {
			pct = cpuPercent(hostSample.cpu[i], t)
		}
		if i == 0 {
			s.CPU = pct
		} else {
			s.Core = append(s.Core, pct)
		}
	}
	load, _ := os.ReadFile("/proc/loadavg")
	s.Load, s.Cores = parseLoad(string(load)), runtime.NumCPU()
	mem, _ := os.ReadFile("/proc/meminfo")
	s.RAM = parseMeminfo(string(mem))
	s.GPU = readGPU()
	s.Disk = readDisk("/")
	hostSample.at, hostSample.cpu, hostSample.stats = time.Now(), now, s
	return s
}

func readCPUTimes() []cpuTimes {
	data, _ := os.ReadFile("/proc/stat")
	return parseCPUTimes(string(data))
}

func parseCPUTimes(stat string) []cpuTimes {
	var all []cpuTimes
	for _, line := range strings.Split(stat, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 9 || !strings.HasPrefix(fields[0], "cpu") {
			continue
		}
		var t cpuTimes
		for i, f := range fields[1:9] {
			n, _ := strconv.ParseUint(f, 10, 64)
			t.total += n
			if i != 3 && i != 4 {
				t.busy += n
			}
		}
		all = append(all, t)
	}
	return all
}

func cpuPercent(was, now cpuTimes) *int {
	if now.total <= was.total || now.busy < was.busy {
		return nil
	}
	pct := int((now.busy - was.busy) * 100 / (now.total - was.total))
	return &pct
}

func parseLoad(loadavg string) float64 {
	first, _, _ := strings.Cut(loadavg, " ")
	load, _ := strconv.ParseFloat(first, 64)
	return load
}

func parseMeminfo(meminfo string) *hostUsage {
	kb := map[string]uint64{}
	for _, line := range strings.Split(meminfo, "\n") {
		if f := strings.Fields(line); len(f) >= 2 {
			kb[f[0]], _ = strconv.ParseUint(f[1], 10, 64)
		}
	}
	total, free := kb["MemTotal:"], kb["MemAvailable:"]
	if total == 0 || free > total {
		return nil
	}
	return &hostUsage{Used: (total - free) * 1024, Total: total * 1024}
}

func readGPU() *hostUsage {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "nvidia-smi", "--query-gpu=memory.used,memory.total", "--format=csv,noheader,nounits").Output()
	if err != nil {
		return nil
	}
	return parseGPU(string(out))
}

func parseGPU(csv string) *hostUsage {
	var sum hostUsage
	for _, line := range strings.Split(strings.TrimSpace(csv), "\n") {
		used, total, ok := strings.Cut(line, ",")
		u, uerr := strconv.ParseUint(strings.TrimSpace(used), 10, 64)
		t, terr := strconv.ParseUint(strings.TrimSpace(total), 10, 64)
		if !ok || uerr != nil || terr != nil {
			return nil
		}
		sum.Used += u << 20
		sum.Total += t << 20
	}
	return &sum
}

func readDisk(path string) *hostUsage {
	var fs syscall.Statfs_t
	if err := syscall.Statfs(path, &fs); err != nil {
		return nil
	}
	size := uint64(fs.Bsize)
	used := (fs.Blocks - fs.Bfree) * size
	return &hostUsage{Used: used, Total: used + fs.Bavail*size}
}
