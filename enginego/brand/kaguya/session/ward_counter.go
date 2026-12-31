package session

import (
	"strconv"
	"time"

	"kizuna/enginego/brand/kaguya/vm"
)

type wardGain struct {
	stat, from, to, limit int32
}

// GaugeCountDialog reads up to three (stat, delta, cap) triples starting
// at prog_param10. The index at 0x565960 selects a VM variable, not the
// speaker or current map position. A choice can update two stats at once.
func (s *Session) applyWardCounter() vm.Suspend {
	v := s.machine.Variables()
	var effect routeStatEffect
	var steps int32
	for i := int32(0); i < min(3, v.Get(13)); i++ {
		base := 23 + i*3
		stat, delta, limit := v.Get(base), v.Get(base+1), v.Get(base+2)
		if stat < 0 || stat >= 10 || limit < 0 {
			continue
		}
		from := v.Get(58+stat)
		to := int32(min(int64(limit), int64(from)+int64(delta)))
		effect.gains[effect.gainCount] = wardGain{stat, from, to, limit}
		effect.gainCount++
		steps = max(steps, to-from)
		// The next branch tests the new value even in skip mode. Rendering
		// or dismissing the panel must never reapply the delta.
		v.Set(58+stat, to)
	}
	if s.vrmSkip || steps == 0 {
		return vm.Continue
	}
	effect.start = time.Now()
	effect.lead = tickTime(int64(min(3600, max(0, v.Get(16)))))
	effect.interval = tickTime(int64(min(3600, max(1, v.Get(17)))))
	effect.hold = tickTime(int64(min(3600, max(1, v.Get(18)))))
	effect.to = steps
	effect.end = effect.start.Add(effect.lead + effect.interval*time.Duration(steps) + effect.hold)
	s.routeStat = effect
	s.waitUntil = effect.end
	s.invalidate()
	return vm.Yield
}

// Native positions are indexed by the number of simultaneous changes.
// Use the fixed digit cells so crossing 9 -> 10 doesn't move the panel.
func (s *Session) drawWardCounter(now time.Time) {
	e := &s.routeStat
	const prefix = "好感度_"
	xs := [...]int{547, 438, 656, 329, 547, 765}
	names := [...]string{"好感度", "淫乱度", "独占欲", "藤夏"}
	start := e.gainCount*(e.gainCount-1)/2
	steps := e.count(now)
	for i, gain := range e.gains[:e.gainCount] {
		x := xs[start+i]
		kind := gain.stat % 3
		if gain.stat == 9 {
			kind = 3
		}
		stem := prefix + names[kind] + "_枠"
		s.vrmAt(stem+".alp", x, 284)
		value := min(gain.to, gain.from+steps)
		if value > gain.from {
			s.vrmAt(stem+"UP.alp", x+2, 286)
			s.vrmAt(prefix+"UPアイコン.alp", x+138, 295)
		}
		if value >= gain.limit {
			s.vrmAt(prefix+"MAXアイコン.alp", x+138, 367)
		}
		ones := x+70
		if value >= 10 {
			ones += 24
			s.vrmAt(prefix+strconv.Itoa(int(value/10%10))+".alp", ones-48, 347)
		}
		s.vrmAt(prefix+strconv.Itoa(int(value%10))+".alp", ones, 347)
	}
	s.scheduleAnimation(minTimeForWard(e, now))
}

func minTimeForWard(e *routeStatEffect, now time.Time) time.Time {
	next := e.start.Add(e.lead + time.Duration(e.count(now)+1)*e.interval)
	if e.count(now) >= e.to || next.After(e.end) {
		return e.end
	}
	return next
}
