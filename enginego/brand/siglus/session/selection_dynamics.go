// SPDX-License-Identifier: MPL-2.0

package session

import (
	"maps"
	"slices"
	"time"

	"kizuna/enginego/brand/siglus/vm"
)

// Event registries and the tick list share pointers. Rebuild them together so
// a checkpoint cannot accidentally advance events in the abandoned timeline.
type selectionDynamics struct {
	events []*intEventState
	roots map[uint32]*intEventState
	lists map[uint32][]*intEventState
	objects map[objectEventKey]*intEventState
	fogName string
	fogX, fogY *intEventState
	masks []*maskState
	effects []*effectState
	quakes []*quakeState
	frameActions map[uint32]*frameActionReg
	frameLists map[uint32][]*frameActionReg
	objectActions map[objectFrameActionKey]*frameActionReg
}

func snapshotSelectionDynamics(f *formState) selectionDynamics {
	objects, _ := f.extra["objectEvents"].(map[objectEventKey]*intEventState)
	return (selectionDynamics{
		events: f.events, roots: f.intEventRoots, lists: f.intEventLists, objects: objects,
		fogName: f.fogName, fogX: f.fogXEv, fogY: f.fogYEv,
		masks: f.masks, effects: f.effects, quakes: f.quakes,
		frameActions: f.frameActions, frameLists: f.frameActionLists, objectActions: f.objectFrameActions,
	}).clone()
}

func (s selectionDynamics) restore(f *formState, now time.Time) {
	d := s.clone()
	f.events, f.intEventRoots, f.intEventLists = d.events, d.roots, d.lists
	f.extra["objectEvents"] = d.objects
	f.fogName, f.fogXEv, f.fogYEv = d.fogName, d.fogX, d.fogY
	f.masks, f.effects, f.quakes = d.masks, d.effects, d.quakes
	f.frameActions, f.frameActionLists, f.objectFrameActions = d.frameActions, d.frameLists, d.objectActions
	f.lastEventTick = now
	for _, key := range [...]string{"faLastTime", "faPendingFinishes", "quakeLast", "shakeLast"} {
		delete(f.extra, key)
	}
}

func (s selectionDynamics) clone() selectionDynamics {
	copies := make(map[*intEventState]*intEventState, len(s.events))
	event := func(original *intEventState) *intEventState {
		if original == nil {
			return nil
		}
		if out := copies[original]; out != nil {
			return out
		}
		out := *original
		copies[original] = &out
		return &out
	}
	events := func(src []*intEventState) []*intEventState {
		return transformSelectionSlice(src, event)
	}
	return selectionDynamics{
		events: events(s.events), roots: transformSelectionMap(s.roots, event),
		lists: transformSelectionMap(s.lists, events), objects: transformSelectionMap(s.objects, event),
		fogName: s.fogName, fogX: event(s.fogX), fogY: event(s.fogY),
		masks: transformSelectionSlice(s.masks, func(src *maskState) *maskState {
			if src == nil {
				return nil
			}
			out := *src
			out.xEv, out.yEv = event(src.xEv), event(src.yEv)
			out.extra, out.scriptEvents = maps.Clone(src.extra), transformSelectionMap(src.scriptEvents, event)
			return &out
		}),
		effects: transformSelectionSlice(s.effects, func(src *effectState) *effectState {
			if src == nil {
				return nil
			}
			out := *src
			out.events = transformSelectionMap(src.events, event)
			return &out
		}),
		quakes: transformSelectionSlice(s.quakes, func(src *quakeState) *quakeState {
			if src == nil {
				return nil
			}
			out := *src
			return &out
		}),
		frameActions: transformSelectionMap(s.frameActions, cloneSelectionFrameAction),
		frameLists: transformSelectionMap(s.frameLists, func(list []*frameActionReg) []*frameActionReg {
			return transformSelectionSlice(list, cloneSelectionFrameAction)
		}),
		objectActions: transformSelectionMap(s.objectActions, cloneSelectionFrameAction),
	}
}

func cloneSelectionFrameAction(src *frameActionReg) *frameActionReg {
	if src == nil {
		return nil
	}
	out := *src
	out.formChain, out.objectChain = slices.Clone(src.formChain), slices.Clone(src.objectChain)
	out.args = transformSelectionSlice(src.args, func(arg vm.Value) vm.Value {
		if chain, ok := arg.AsElement(); ok {
			return vm.ElementValue(slices.Clone(chain))
		}
		return arg
	})
	return &out
}

func transformSelectionMap[K comparable, V any](src map[K]V, clone func(V) V) map[K]V {
	out := make(map[K]V, len(src))
	for key, value := range src {
		out[key] = clone(value)
	}
	return out
}

func transformSelectionSlice[V any](src []V, clone func(V) V) []V {
	out := make([]V, len(src))
	for i, value := range src {
		out[i] = clone(value)
	}
	return out
}
