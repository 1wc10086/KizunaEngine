package game

// 本文件移植已呈现画面的 PC 缩略图缓存：
// expected_plane_key / choice_plane_id / finish_present_metadata /
// after_present 与 export_presented_pc_save 的复用分支。
//
// 宿主每呈现一帧就调用 AfterPresent（或通过 Surface 取画面）。缓存只在
// "无消息窗口"缩略图模式（pc_thumbnail_without_message）下保存像素；
// 其它模式只记录位置键，导出时仍重新采样最近呈现的表面。

import (
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
)

// planeKey 是"这一帧画面应该长什么样"的可比较键，字段顺序与参考
// GameSession::PlaneKey 一致。
type planeKey struct {
	Wait             int32
	DialogueSequence int32
	WindowVisible    int32
	DrawMessage      int32
	ChoicePlane      int32
	Reserved         int32
}

// thumbnailPosition 记录缓存像素对应的画面位置。
type thumbnailPosition struct {
	Plane  planeKey
	Word   uint32
	Script string
}

// matches 复刻参考 ThumbnailPosition::matches。
func (p thumbnailPosition) matches(plane planeKey, frame FrameState) bool {
	return p.Plane == plane && p.Word == frame.Word && p.Script == frame.Script
}

// choicePlaneID 是选择肢画面的稳定哈希；没有选择肢时为 0。
func (s *Session) choicePlaneID() int32 {
	if s.frame.Wait != WaitChoice || !s.frame.HasSelection {
		return 0
	}
	selection := &s.frame.Selection
	hash := uint32(2166136261)
	mix := func(value uint32) {
		hash ^= value
		hash *= 16777619
	}
	mixBytes := func(text string) {
		mix(uint32(len(text)))
		for i := 0; i < len(text); i++ {
			mix(uint32(text[i]))
		}
	}
	mix(s.choiceSequence)
	mix(uint32(selection.Serial))
	mix(uint32(selection.Special))
	mix(uint32(selection.AutoSelect))
	mix(uint32(len(selection.Messages)))
	for _, message := range selection.Messages {
		mixBytes(message)
	}
	mix(uint32(len(selection.Options)))
	for _, option := range selection.Options {
		mixBytes(option)
	}
	signed := int32(hash)
	if signed == 0 {
		return 1
	}
	return signed
}

// expectedPlaneKey 复刻参考 expected_plane_key。
func (s *Session) expectedPlaneKey() planeKey {
	if s.hasUIMode {
		return planeKey{}
	}
	draw := s.DrawMessage()
	hasDialogue := s.frame.Wait == WaitDialogue || draw == DrawRetainedMessage
	checkWindow := s.frame.Wait == WaitDialogue || s.frame.Wait == WaitDraw
	key := planeKey{
		Wait:        int32(s.frame.Wait),
		DrawMessage: int32(draw),
		ChoicePlane: s.choicePlaneID(),
	}
	if hasDialogue {
		key.DialogueSequence = int32(s.frame.Dialogue.Sequence)
	}
	if checkWindow && s.frame.Dialogue.WindowVisible {
		key.WindowVisible = 1
	}
	return key
}

// recordPresentedPosition 记录最近呈现帧的位置键。
func (s *Session) recordPresentedPosition() {
	s.presentedPCThumbnailPosition = thumbnailPosition{
		Plane:  s.expectedPlaneKey(),
		Word:   s.frame.Word,
		Script: s.frame.Script,
	}
	s.hasPresentedPCThumbnail = true
}

// finishPresentMetadata 复刻参考 finish_present_metadata：
// 只有对白/选择/地点/SELECTCHART 画面才留下缩略图位置；
// "无消息窗口"模式同时把合成场景缩成缩略图缓存。
func (s *Session) finishPresentMetadata() {
	wait := s.frame.Wait
	chart := wait == WaitModal && s.frame.HasModal && s.frame.Modal.Mode == nnnruntime.ModeSelectChart
	if s.hasUIMode || (wait != WaitDialogue && wait != WaitChoice && wait != WaitPlace && !chart) {
		s.hasPresentedPCThumbnail = false
		return
	}
	s.recordPresentedPosition()
	if !s.pcThumbnailWithoutMessage() {
		return
	}
	image := s.renderer.SceneSurface()
	width, height := s.pcThumbnailWidth, s.pcThumbnailHeight
	if image == nil || image.Width <= 0 || image.Height <= 0 || width < 1 || height < 1 ||
		len(image.RGB) < image.Width*image.Height*3 {
		s.hasPresentedPCThumbnail = false
		return
	}
	pixels := make([]uint32, width*height)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			offset := ((y*image.Height/height)*image.Width + x*image.Width/width) * 3
			pixels[y*width+x] = uint32(image.RGB[offset])<<16 |
				uint32(image.RGB[offset+1])<<8 | uint32(image.RGB[offset+2])
		}
	}
	s.presentedPCThumbnail = pixels
}

// AfterPresent 在宿主真正呈现一帧后调用：记录缩略图位置，并在需要时缓存像素。
// 对应参考 GameSession::after_present / after_present_gpu。
func (s *Session) AfterPresent() {
	if s.frame.Wait == WaitNativePanel {
		s.paintNativePanel(&s.nativePanel)
		s.nativePanel.Presented = s.nativePanel.Surface
		s.nativePanel.NeedsPresent = false
		s.recordPresentedPosition()
		if s.nativePanel.output().Finished {
			s.finishNativePanel()
			s.hasPresentedPCThumbnail = false
		}
		return
	}
	s.renderer.AfterPresent()
	s.finishPresentMetadata()
}
