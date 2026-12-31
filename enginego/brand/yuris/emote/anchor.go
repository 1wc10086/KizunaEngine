// SPDX-License-Identifier: GPL-3.0-or-later

package emote

// StepFrameAnchor runs after ordinary transforms for the whole motion and
// before MeshChain and nested motion evaluation (sub_10351120). Positions
// read by all constraints are the original, unshifted XYZ of this scope.
func anchorMotionShift(layers []motionLayerPose) [3]float64 {
	var low, exact, high [3]float64
	var hasExact [3]bool
	var byPath, targets map[string][3]float64
	for i := range layers {
		layer := &layers[i]
		sample := layer.sample.state
		if layer.layer.kind != 9 || !sample.hasAnchorTarget {
			continue
		}
		mode := anchorModeWithFlip(layer.layer.anchorMode, layer.context.linear)
		if mode < 0 || mode > 8 {
			continue
		}
		axis := mode / 3
		if byPath == nil {
			byPath, targets = anchorScopePositions(layers)
		}
		current := byPath[layer.path]
		target, ok := targets[sample.anchorTarget]
		if !ok {
			target = layers[0].context.position()
		}
		delta := target[axis] - current[axis]
		switch mode % 3 {
		case 0:
			low[axis] = min(low[axis], delta)
		case 1:
			exact[axis], hasExact[axis] = delta, true
		case 2:
			high[axis] = max(high[axis], delta)
		}
	}
	for axis := range exact {
		// Last exact constraint wins, then the largest positive adjustment,
		// then the most negative. Zero exact adjustments still override both.
		if !hasExact[axis] {
			exact[axis] = high[axis]
			if exact[axis] == 0 {
				exact[axis] = low[axis]
			}
		}
	}
	return exact
}

func anchorScopePositions(layers []motionLayerPose) (byPath, targets map[string][3]float64) {
	byPath = make(map[string][3]float64, len(layers))
	targets = make(map[string][3]float64, len(layers))
	// Anchor current uses an exact path; its target uses the first label or
	// path match in traversal order. Keep the two lookups distinct.
	for i := len(layers) - 1; i >= 0; i-- {
		layer := &layers[i]
		position := layer.context.position()
		byPath[layer.path], targets[layer.path] = position, position
		if layer.layer.hasLabel || layer.layer.label != "" {
			targets[layer.layer.label] = position
		}
	}
	return byPath, targets
}

func anchorModeWithFlip(mode int, linear linearPose) int {
	if linear.flipX {
		switch mode {
		case 0:
			mode = 2
		case 2:
			mode = 3 // The native X mapping is asymmetric.
		}
	}
	if linear.flipY {
		switch mode {
		case 3:
			mode = 5
		case 5:
			mode = 3
		}
	}
	return mode
}
