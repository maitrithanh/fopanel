package main

import (
	"strconv"
	"strings"
	"time"
)

// cronSpec holds one bitmask per field: minute hour day month weekday.
type cronSpec struct {
	f              [5]uint64
	domAny, dowAny bool
}

func parseCron(s string) (cronSpec, error) {
	var c cronSpec
	parts := strings.Fields(s)
	if len(parts) != 5 {
		return c, bad("schedule %q needs 5 fields: minute hour day month weekday", s)
	}
	lim := [5][2]int{{0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 7}}
	for i, p := range parts {
		for _, item := range strings.Split(p, ",") {
			rng, stepS, hasStep := strings.Cut(item, "/")
			lo, hi, step := lim[i][0], lim[i][1], 1
			var err error
			if hasStep {
				if step, err = strconv.Atoi(stepS); err != nil || step < 1 {
					return c, bad("bad step in schedule %q", s)
				}
			}
			if rng != "*" {
				a, b, isRange := strings.Cut(rng, "-")
				if lo, err = strconv.Atoi(a); err != nil {
					return c, bad("bad number in schedule %q", s)
				}
				if isRange {
					if hi, err = strconv.Atoi(b); err != nil {
						return c, bad("bad number in schedule %q", s)
					}
				} else if !hasStep {
					hi = lo
				}
			}
			if lo < lim[i][0] || hi > lim[i][1] || lo > hi {
				return c, bad("value out of range in schedule %q", s)
			}
			for v := lo; v <= hi; v += step {
				c.f[i] |= 1 << v
			}
		}
	}
	if c.f[4]&(1<<7) != 0 { // 7 is Sunday too
		c.f[4] |= 1
	}
	c.domAny, c.dowAny = strings.HasPrefix(parts[2], "*"), strings.HasPrefix(parts[4], "*")
	return c, nil
}

func (c cronSpec) match(t time.Time) bool {
	has := func(i, v int) bool { return c.f[i]&(1<<v) != 0 }
	if !has(0, t.Minute()) || !has(1, t.Hour()) || !has(3, int(t.Month())) {
		return false
	}
	dom, dow := has(2, t.Day()), has(4, int(t.Weekday()))
	if c.domAny || c.dowAny {
		return dom && dow
	}
	return dom || dow // classic cron: either matches when both are restricted
}

func (p *Panel) cronLoop() {
	for {
		now := time.Now()
		next := now.Truncate(time.Minute).Add(time.Minute)
		time.Sleep(time.Until(next))
		for name, a := range p.st.view().Apps {
			if a.Current == "" {
				continue
			}
			for _, c := range a.Crons {
				if spec, err := parseCron(c.Spec); err == nil && spec.match(next) && !a.Stopped {
					go p.runCron(a, c)
				}
			}
			if spec, err := parseCron(a.BackupCron); err == nil && spec.match(next) {
				go func() {
					if _, err := p.backup(name); err != nil {
						p.appLog(name, "backup failed: "+err.Error())
						p.audit("cron", "backup failed", name+": "+err.Error())
					}
				}()
			}
		}
	}
}

func (p *Panel) runCron(a *App, c Cron) {
	key := a.Name + "\x00" + c.Spec + "\x00" + c.Command
	if _, running := p.cronBusy.LoadOrStore(key, true); running {
		p.appLog(a.Name, "cron skipped, previous run still going: "+c.Command)
		return
	}
	defer p.cronBusy.Delete(key)
	p.appLog(a.Name, "cron: "+c.Command)
	if err := p.execInApp(p.ctx, a, c.Command, p.logFor(a.Name)); err != nil {
		p.appLog(a.Name, "cron failed: "+err.Error())
	}
}
