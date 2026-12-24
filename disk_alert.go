package main

import (
	"os"
	"sync"
	"time"
)

const (
	diskLow      = 25 << 30
	diskCritical = 10 << 30
	diskRecover  = 5 << 30
	diskSession  = "host-disk"
)

type diskWatch struct {
	sync.Mutex
	level int
	since time.Time
}

var diskAlert diskWatch

func (d *diskWatch) add(needs []liveNeed, disk *hostUsage, now time.Time) []liveNeed {
	if disk == nil || disk.Used > disk.Total {
		return needs
	}
	d.Lock()
	defer d.Unlock()
	free := disk.Total - disk.Used
	level := diskLevel(free)
	if level < d.level && diskLevel(free-min(diskRecover, free)) == d.level {
		level = d.level
	}
	if level != d.level {
		d.level, d.since = level, now
	}
	if level == 0 {
		return needs
	}
	text := "Disk is nearly full: under 25 GB free"
	if level == 2 {
		text = "Disk is almost out: under 10 GB free"
	}
	host, _ := os.Hostname()
	return append(needs, liveNeed{Session: diskSession, Tab: host, Label: "disk", WaitingFor: text, Since: d.since})
}

func diskLevel(free uint64) int {
	switch {
	case free < diskCritical:
		return 2
	case free < diskLow:
		return 1
	}
	return 0
}
