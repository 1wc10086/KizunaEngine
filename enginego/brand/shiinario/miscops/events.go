package miscops

import (
	"fmt"
	"sort"

	"kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/brand/shiinario/vm"
)

// wmTimer is ScnMessage::Timer (Events.cpp FireTimers): the message hooks
// see for a due timer, with wParam the timer id.
const wmTimer int32 = 0x0113

// registerEvents ports ScnVm.Events.cpp. The 0AFA timers and the 0849
// message slots are kept in both this package's tables and the machine's
// (RegisterMessageSlot), and one round hook — registered here, once per
// Machine — fires due timers before painting, where
// ScnVm::FireTimers runs in RunFrame.
func (s *state) registerEvents() {
	// 0AF0 slot: the slot run on WM_TIMER when no message hook takes it.
	s.add(0x0AF0, globalWriter(globalTimer))

	if !s.timerHook {
		s.timerHook = true
		s.m.AddRoundHook(func(*runtime.Machine) { s.fireTimers() })
	}

	// 0AFA id, ms, v: SetTimer. The period is at least 1 ms and v receives
	// the timer id.
	s.add(0x0AFA, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 2)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		period := args[1]
		if period < 1 {
			period = 1
		}
		s.timers[args[0]] = timerState{period: uint32(period), next: s.now() + uint32(period)}
		return finish(store(m, task, instruction, 2, args[0]))
	})

	// 0AFB id: KillTimer. An unknown timer is a script error, as the engine's
	// returning 2 is.
	s.add(0x0AFB, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 1)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		if _, found := s.timers[args[0]]; !found {
			return runtime.StatusScriptError, fmt.Errorf("miscops: 0AFB timer %d was not set", args[0])
		}
		delete(s.timers, args[0])
		return runtime.StatusOK, nil
	})

	// 0848: no slot runs on single messages any more. The opcode takes no
	// operand (native evaluates none); every registration this package
	// mirrored into the machine is cleared.
	s.add(0x0848, func(m *runtime.Machine, _ *vm.Task, _ *vm.Instruction) (runtime.Status, error) {
		seen := make(map[int32]bool)
		for _, entry := range s.messageSlots {
			if !seen[entry.message] {
				seen[entry.message] = true
				m.ClearMessageSlots(entry.message, -1)
			}
		}
		s.messageSlots = nil
		return runtime.StatusOK, nil
	})

	// 0849 message, slot: run that slot for that message, once however often
	// it is asked.
	s.add(0x0849, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 2)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		if args[1] < 0 || int(args[1]) >= vm.SlotCount {
			return runtime.StatusScriptError, fmt.Errorf("miscops: 0849 slot %d is outside [0,%d)", args[1], vm.SlotCount)
		}
		entry := messageSlot{message: args[0], slot: args[1]}
		for _, existing := range s.messageSlots {
			if existing == entry {
				return runtime.StatusOK, nil
			}
		}
		s.messageSlots = append(s.messageSlots, entry)
		m.RegisterMessageSlot(args[0], int(args[1]))
		return runtime.StatusOK, nil
	})

	// 084A message, slot: take that slot off the message (slot -1: every slot
	// registered for that message).
	s.add(0x084A, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 2)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		kept := s.messageSlots[:0]
		for _, entry := range s.messageSlots {
			if entry.message == args[0] && (entry.slot == args[1] || args[1] == -1) {
				continue
			}
			kept = append(kept, entry)
		}
		s.messageSlots = kept
		m.ClearMessageSlots(args[0], int(args[1]))
		return runtime.StatusOK, nil
	})
}

// fireTimers is ScnVm::FireTimers: a timer whose next due time has passed
// fires once — first to MessageHook(WM_TIMER, id, 0), else to the 0AF0 slot
// of global 0x4880AC run synchronously — and its next due time advances by
// its period, or to now+period when the backlog is already past. Ids fire in
// ascending order (native iterates its map, whose order scripts cannot
// rely on); a slot run may kill or re-set timers, so each id is re-read.
func (s *state) fireTimers() {
	if len(s.timers) == 0 {
		return
	}
	now := s.now()
	ids := make([]int32, 0, len(s.timers))
	for id := range s.timers {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		timer, found := s.timers[id]
		if !found {
			continue
		}
		if int32(now-timer.next) < 0 {
			continue // not due yet (signed wrap, as native compares)
		}
		next := timer.next + timer.period
		if int32(now-next) >= 0 {
			next = now + timer.period
		}
		s.timers[id] = timerState{period: timer.period, next: next}
		if s.m.MessageHook(wmTimer, id, 0) {
			continue
		}
		if slot := s.m.EngineGlobalOr(globalTimer, -1); slot >= 0 && int(slot) < vm.SlotCount {
			s.m.RunSlotSync(int(slot))
		}
	}
}
