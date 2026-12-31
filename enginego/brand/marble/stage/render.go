package stage

import "kizuna/enginego/core/layers"

type Loader = layers.Loader
type Renderer = layers.Renderer

func NewRenderer(load Loader) *Renderer {
	return layers.NewRenderer(Width, Height, true, load)
}
