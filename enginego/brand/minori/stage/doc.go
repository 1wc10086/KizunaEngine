// Package stage 移植自 Rust 参考 crates/engine/src/scene.rs 与 stage_fx.rs：
// Minori 舞台的状态机（背景/立绘/命名图层、转场、卷轴、震屏、消息打字、
// 表情动画、粒子特效、取景框与插图层）以及纯 Go 的软件绘制入口。
//
// 兼容性边界：
//   - 坐标、z 排序、透明度、转场计时、卷轴/抖动、动画帧推进逐条对照原实现；
//     原代码里的整数截断、饱和加减和 100 Hz 时钟都保留。
//   - wgpu/GPU、音频、影片解码与 Android 宿主不在本包内。影片只保留
//     MovieRequest/MovieState 状态，没有画面解码。
//   - gfx 只提供整块位图平移/翻转/遮罩/缩放，没有旋转与逐像素着色器；
//     前景旋转按 FgRotation 状态在软件合成器中变换。
//   - 存档恢复沿用原 system key，但宿主的复合值用 JSON 而不是 RON，
//     详见 save.go 的说明。
package stage
