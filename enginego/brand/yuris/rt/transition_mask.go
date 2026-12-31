package rt

// applyLayerMaskTransformFrom records the paired layer's display operations
// independently of its composited pixels. When a transition samples the base
// of a SIZE source, that source's own transforms must not leak into the mask.
func (g *GfxState) applyLayerMaskTransformFrom(layer *Layer, op *ImageOp) {
	if op.Action.IsScale() && string(op.Source) != string(layer.ID) {
		layer.maskTransform = 0
	}
	layer.maskTransform ^= maskTransformForAction(op.Action.Kind)
}

func (g *GfxState) transitionMaskTransform(id LayerID, cache *probeCache) TransitionMaskTransform {
	key := string(id)
	if g.pixelComposer != nil {
		if node := g.nodes[key]; node != nil {
			return node.layer.maskTransform
		}
		return 0
	}
	if transform, ok := cache.maskTransforms[key]; ok {
		return transform
	}
	// Unbound frames still replay their command log. Reduce only the paired
	// layer's entries, as in yu-gfx::transition_mask_transform.
	var transform TransitionMaskTransform
	for i := range g.imageLog {
		op := &g.imageLog[i]
		if !op.Status.Executable {
			continue
		}
		target := op.Target
		if len(target) == 0 {
			target = op.Source
		}
		if string(target) == key {
			if op.Action.IsScale() && string(op.Source) != key {
				transform = 0
			}
			transform ^= maskTransformForAction(op.Action.Kind)
		}
	}
	if cache.maskTransforms == nil {
		cache.maskTransforms = make(map[string]TransitionMaskTransform)
	}
	cache.maskTransforms[key] = transform
	return transform
}

func (r *renderCtx) transitionBaseFill(id *LayerID) *[4]uint8 {
	if id != nil {
		if layer := r.layers[string(*id)]; layer != nil {
			return layer.Fill
		}
	}
	return nil
}
