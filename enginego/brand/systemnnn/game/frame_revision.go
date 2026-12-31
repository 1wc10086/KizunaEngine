package game

// FrameRevision 返回当前合成画面的单调修订号。
//
// 图层内容每变一次（绑定、特效推进、wipe 进度、清屏…）render.Layers 都会
// 递增 Revision。宿主用它判断"位图是否真的变了"，避免在静止对白时每
// 16ms 把 3.7MB 的画面重复拷贝/上传。
func (s *Session) FrameRevision() uint64 {
	if s.renderer == nil {
		return 0
	}
	return s.renderer.Revision
}
