// SPDX-License-Identifier: MPL-2.0

package vm

// ReplaceSceneSource is paired with restoring saved execution state or
// starting a new scene. Every cached scene number and command offset belongs
// to the previous package, so they must be invalidated as a unit.
func (v *VM) ReplaceSceneSource(source SceneSource) {
	v.scenes = source
	v.sceneStreams = nil
	v.sceneStreamBytes = 0
	clear(v.sceneNameResolveCache)
	clear(v.userCmdResolveCache)
	v.savePoint = nil
	v.selPointStack = nil
}
