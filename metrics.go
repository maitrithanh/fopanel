package main

import (
	"math"
	"slices"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/mem"
)

// sample is one point of the dashboard chart; both values are percentages.
type sample struct {
	T   int64   `json:"t"`
	CPU float64 `json:"cpu"`
	Mem float64 `json:"mem"`
}

const (
	sampleEvery = 5 * time.Second
	sampleKeep  = 360 // 30 minutes, in memory only
)

func (p *Panel) sampleLoop() {
	cpu.Percent(0, false) // the first call only sets the starting point
	time.Sleep(time.Second)
	for {
		p.takeSample()
		time.Sleep(sampleEvery)
	}
}

func (p *Panel) takeSample() {
	c, err := cpu.Percent(0, false)
	m, err2 := mem.VirtualMemory()
	if err != nil || err2 != nil || len(c) == 0 {
		return
	}
	p.histMu.Lock()
	defer p.histMu.Unlock()
	round := func(v float64) float64 { return math.Round(v*10) / 10 }
	p.hist = append(p.hist, sample{time.Now().Unix(), round(c[0]), round(100 * float64(m.Total-m.Available) / float64(m.Total))})
	if n := len(p.hist) - sampleKeep; n > 0 {
		p.hist = slices.Delete(p.hist, 0, n)
	}
}

func (p *Panel) history() []sample {
	p.histMu.Lock()
	defer p.histMu.Unlock()
	return append([]sample{}, p.hist...)
}
