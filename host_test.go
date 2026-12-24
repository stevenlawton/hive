package main

import "testing"

func TestCPUPercent(t *testing.T) {
	was := parseCPUTimes("cpu  100 0 100 700 100 0 0 0 0 0\ncpu0 1 2 3 4 5 6 7 8\n")
	now := parseCPUTimes("cpu  160 0 140 780 120 0 0 0 0 0\n")
	if len(was) != 2 {
		t.Fatalf("got %d rows, want the total and one core", len(was))
	}
	got := cpuPercent(was[0], now[0])
	if got == nil || *got != 50 {
		t.Fatalf("got %v, want 50", got)
	}
	if cpuPercent(now[0], now[0]) != nil {
		t.Fatal("no elapsed time should give no reading")
	}
}

func TestParseMeminfo(t *testing.T) {
	got := parseMeminfo("MemTotal: 1000 kB\nMemFree: 100 kB\nMemAvailable: 400 kB\n")
	if got == nil || got.Used != 600*1024 || got.Total != 1000*1024 {
		t.Fatalf("got %+v", got)
	}
}

func TestParseGPU(t *testing.T) {
	got := parseGPU("288, 5120\n")
	if got == nil || got.Used != 288<<20 || got.Total != 5120<<20 {
		t.Fatalf("got %+v", got)
	}
	if parseGPU("NVIDIA-SMI has failed\n") != nil {
		t.Fatal("unreadable output should give no reading")
	}
}
