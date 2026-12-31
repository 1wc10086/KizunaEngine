// Package stage projects Marble’s 800×600 screen into the shared presentation
// layer. Native transitions and actor coverage stay in the Marble driver.
package stage

import (
	"image"

	"kizuna/enginego/core/layers"
)

const (
	Width  = 800
	Height = 600
)

var bounds = image.Rect(0, 0, Width, Height)

type Layer = layers.Layer
type Scene = layers.Scene
type Frame = layers.Frame

func Sprite(name string, x, y int) Layer { return layers.Sprite(name, x, y) }
func Piece(name string, src image.Rectangle, x, y int) Layer {
	return layers.Piece(name, src, x, y)
}
func Rect(rect image.Rectangle, argb uint32) Layer { return layers.Rect(rect, argb) }
func EncodeBGRA(dst []byte, src image.Image) int    { return layers.EncodeBGRA(dst, src) }
