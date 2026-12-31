// SPDX-License-Identifier: GPL-3.0-or-later

package emote

type motionPriority struct {
	at      float64
	indices []any
}

func parseMotionPriority(frames []any, layerCount int) []motionPriority {
	// Only authored layer indices can influence ordering. Leave frames
	// in authored order; a repeated time selects the last matching key.
	limit := min(len(frames), maxFrameKeys)
	var priority []motionPriority
	if layerCount != 0 {
		for _, raw := range frames[:limit] {
			frame := object(raw)
			priority = append(priority, motionPriority{at: number(frame["time"], 0), indices: values(frame["content"])})
		}
	}
	return priority
}

func (m *motion) emissionRanks(now float64) []int {
	if len(m.priority) == 0 {
		return nil
	}
	current := m.priority[0].indices
	for _, frame := range m.priority {
		if frame.at > now {
			break
		}
		current = frame.indices
	}
	if current == nil {
		return nil
	}
	ranks := make([]int, m.layerCount)
	// Native priority tables contain zero-based indices into the preorder
	// layer array (after the synthetic player root) and are read backwards.
	for i := len(current) - 1; i >= 0; i-- {
		if index := tag(current[i], -1); index >= 0 && index < len(ranks) && ranks[index] == 0 {
			ranks[index] = len(current) - i
		}
	}
	next := len(current) + 1
	for i := range ranks {
		if ranks[i] == 0 {
			ranks[i], next = next, next+1
		}
	}
	return ranks
}
