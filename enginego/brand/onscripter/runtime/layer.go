package runtime

// 本文件对应 builtin_layer.h：把 snow.dll / hana.dll / oldmovie.dll
// 这类 NScripter"图层特效"插件内建成 Go 的 Layer。
//
// 图层动画不是普通位图：Animation.TransMode == TransLayer 时，像素由
// Layer 处理器每帧更新并直接画到目标画布上，动画本身只负责计时。

// MaxLayerNum 对应原版 MAX_LAYER_NUM。
const MaxLayerNum = 32

// Layer 是 builtin_layer.h 的 Layer 接口。
type Layer interface {
	// Update 推进一帧粒子/噪声状态。
	Update()
	// Message 处理 layermessage 的参数串，返回字符串结果（可为空）。
	Message(message string, retInt *int) string
	// Refresh 把当前图层状态画到 surface 的 clip 区域内。
	Refresh(surface *Surface, clip Rect)
	// SetSpriteInfo 绑定精灵数组与代表该图层的动画。
	SetSpriteInfo(spriteInfo []Animation, sprite *Animation)
}

// LayerInfo 对应 builtin_layer.h 的 LayerInfo。
type LayerInfo struct {
	Handler    Layer
	SpriteNum  int
	Interval   uint32
	LastUpdate uint32
}

// LayerAt 返回指定编号的图层槽；越界返回 nil。
func (p *Parser) LayerAt(no int) *LayerInfo {
	if no < 0 || no >= MaxLayerNum {
		return nil
	}
	return &p.Layers[no]
}
