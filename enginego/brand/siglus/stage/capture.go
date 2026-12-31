// SPDX-License-Identifier: MPL-2.0

package stage

import (
	"fmt"
	"path"
	"strings"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/brand/siglus/resource"
	"kizuna/enginego/core"
)

// 画面捕获（Rust capture_frame_rgba / capture_for_object_image 移植）。
//
// CAPTURE_FOR_OBJECT 的图存在 captureForObjectPic，CREATE_CAPTURE 对象直接
// 绑它（与原版 globals.capture_for_object_image 同生命周期：FREE 清除）。
// until 变体只画排序器键 <= (endOrder,endLayer) 的 sprite（Rust 的切线）。
// WIPE 进行中无法按切线分层，回退整帧合成快照（视觉等价于 Rust 在切线处
// 抓到的混合帧，边界对象可能多画，接受近似）。

func (r *Runtime) CaptureFrameBGRA(hasRange bool, endOrder, endLayer int32) ([]byte, int, int) {
	w, h := r.bounds.Dx(), r.bounds.Dy()
	if w <= 0 || h <= 0 {
		return nil, 0, 0
	}
	dst := make([]byte, w*h*4)
	if hasRange && !r.wipe.active {
		r.project()
		r.paintFiltered(dst, r.ops, endOrder, endLayer)
	} else if !r.RenderSnapshot(dst) {
		return nil, 0, 0
	}
	return dst, w, h
}

func (r *Runtime) paintFiltered(dst []byte, sprites []sprite, endOrder, endLayer int32) {
	r.paint(dst, nil)
	// 不能就地过滤 r.ops（wipe 分区还要用）：另起小缓冲（paintOver 只读）。
	// 切线比较与 Rust capture_frame_rgba_until 一致：(order,layer) 有符号字典序。
	buf := make([]sprite, 0, len(sprites))
	for i := range sprites {
		s := sprites[i]
		if sorterLE(s.order, s.layer, endOrder, endLayer) {
			buf = append(buf, s)
		}
	}
	r.paintOver(dst, buf)
}

// CaptureForObject 抓一帧存为对象捕获图（CAPTURE_FOR_OBJECT）。
func (r *Runtime) CaptureForObject(hasRange bool, endOrder, endLayer int32) bool {
	pic := r.capturePicture(hasRange, endOrder, endLayer)
	if pic == nil {
		return false
	}
	r.captureForObjectPic = pic
	return true
}

func (r *Runtime) ClearCaptureForObject() { r.captureForObjectPic = nil }

func (r *Runtime) capturePicture(hasRange bool, endOrder, endLayer int32) *picture {
	px, w, h := r.CaptureFrameBGRA(hasRange, endOrder, endLayer)
	if px == nil {
		return nil
	}
	return r.store.newPicture(format.G00Frame{
		Width: w, Height: h, OriginalWidth: w, OriginalHeight: h, Pixels: px,
	})
}

// bindResolvedPicture 解码已解析路径并绑到对象（捕获文件与缩略图共用）。
func (r *Runtime) bindResolvedPicture(o *object, resolved string) error {
	album, err := r.store.read(resolved)
	if err != nil {
		return err
	}
	if len(album.frames) == 0 || album.frames[0] == nil {
		return fmt.Errorf("no picture frame in %q", resolved)
	}
	o.album, o.picture = album, album.frames[0]
	return nil
}

// bindCaptureFile 把文件图绑到 kind=10 对象（CREATE_FROM_CAPTURE_FILE）。
func (r *Runtime) bindCaptureFile(o *object, file string) bool {
	resolved := ResolveCaptureFile(r.store.gameDir, r.store.roots, file)
	if resolved == "" {
		core.Logf("siglus: OBJECT.CREATE_FROM_CAPTURE_FILE %q not found", file)
		return false
	}
	if err := r.bindResolvedPicture(o, resolved); err != nil {
		core.Logf("siglus: OBJECT.CREATE_FROM_CAPTURE_FILE %q: %v", file, err)
		return false
	}
	return true
}

// resolveThumbFile 按 Rust load_thumb_image_id 找缩略图：只认项目根
// savedata/{no:04}.{png,bmp}（png 优先，no 钳到非负），不查 append 根——
// 原版 save_dir 恒为 project/savedata，与会话写槽的 captureSaveThumb 同目录。
func resolveThumbFile(gameDir string, no int32) string {
	stem := fmt.Sprintf("%04d", max(no, 0))
	for _, ext := range []string{"png", "bmp"} {
		if f := resource.CaseFile(gameDir, "savedata/"+stem+"."+ext); f != "" {
			return f
		}
	}
	return ""
}

// bindThumb 按对象 thumbNo 载入并绑定存档/捕获缩略图（kind=8/11 的
// CREATE、CHANGE_FILE 与快照恢复共用；Rust bind_capture_backend 的对应面）。
// 未命中或解码失败只记日志并留空 picture（对象不可见、类型与编号保留）。
func (r *Runtime) bindThumb(o *object) bool {
	resolved := resolveThumbFile(r.store.gameDir, o.thumbNo)
	if resolved == "" {
		core.Logf("siglus: OBJECT thumb kind=%d no=%d: savedata thumbnail not found", o.kind, o.thumbNo)
		return false
	}
	if err := r.bindResolvedPicture(o, resolved); err != nil {
		core.Logf("siglus: OBJECT thumb kind=%d no=%d %q: %v", o.kind, o.thumbNo, resolved, err)
		return false
	}
	return true
}

// ResolveCaptureFile 按 Rust resolve_capture_file_path 找捕获源文件：
// 根/savedata/save/dat + 追加根，无扩展名时补 png/bmp/jpg/jpeg。
func ResolveCaptureFile(gameDir string, roots []string, name string) string {
	norm := strings.ReplaceAll(strings.TrimSpace(name), "\\", "/")
	if norm == "" {
		return ""
	}
	// 拒绝越界：含 .. 段的脚本路径一律不解析（旧 captureFromFileOK 的包含性
	// 检查在子目录拼接下会被 savedata/.. 绕过，必须在入口统一拦截）。
	for _, seg := range strings.Split(norm, "/") {
		if seg == ".." {
			return ""
		}
	}
	subdirs := []string{"", "savedata", "save", "dat"}
	var candidates []string
	add := func(rel string) {
		for _, sub := range subdirs {
			if sub == "" {
				candidates = append(candidates, rel)
			} else {
				candidates = append(candidates, sub+"/"+rel)
			}
		}
	}
	add(norm)
	if path.Ext(norm) == "" {
		for _, ext := range []string{".png", ".bmp", ".jpg", ".jpeg"} {
			add(norm + ext)
		}
	}
	allRoots := append([]string{gameDir}, roots...)
	for _, root := range allRoots {
		for _, cand := range candidates {
			if f := resource.CaseFile(root, cand); f != "" {
				return f
			}
		}
	}
	return ""
}
