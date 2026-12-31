// SPDX-License-Identifier: MPL-2.0

package stage

import (
	"path"
	"strings"

	"kizuna/enginego/brand/siglus/resource"
	"kizuna/enginego/core"
)

// MaskSpec 是 session 下发的一条遮罩绑定（编号 + 文件名 + 屏幕偏移）。
type MaskSpec struct {
	No   int32
	Name string
	X, Y int32
}

type maskBinding struct {
	pic  *picture
	x, y int32
}

// SetMasks 接收 session 的遮罩表并就地解析纹理（解析结果按文件路径缓存）。
// MASK_NO 的继承在 collectObject 做（Rust apply_object_masks_recursive）。
func (r *Runtime) SetMasks(specs []MaskSpec) {
	if maskSpecsEqual(r.maskSpecs, specs) {
		return
	}
	r.maskSpecs = append(r.maskSpecs[:0], specs...)
	r.maskBindings = make(map[int32]maskBinding, len(specs))
	for _, s := range specs {
		if s.Name == "" {
			continue
		}
		if pic := r.maskPicture(s.Name); pic != nil {
			r.maskBindings[s.No] = maskBinding{pic: pic, x: s.X, y: s.Y}
		}
	}
	r.fxRev++
}

func maskSpecsEqual(a, b []MaskSpec) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// maskPicture 按 Rust resolve_mask_path 解析并加载遮罩图（根/dat/mask 三处，
// 无扩展名时依次试 png/bmp/jpg/jpeg/g00）。解析并缓存到本 Runtime 的小表里。
func (r *Runtime) maskPicture(name string) *picture {
	file := resolveMaskFile(r.store.gameDir, r.store.roots, name)
	if file == "" {
		return nil
	}
	if r.maskCache == nil {
		r.maskCache = make(map[string]*picture)
	}
	if pic, ok := r.maskCache[file]; ok {
		return pic
	}
	album, err := r.store.read(file)
	if err != nil || len(album.frames) == 0 || album.frames[0] == nil {
		core.Logf("siglus: MASK %q: %v", name, err)
		return nil
	}
	pic := album.frames[0]
	r.maskCache[file] = pic
	return pic
}

func resolveMaskFile(gameDir string, roots []string, name string) string {
	norm := strings.ReplaceAll(strings.TrimSpace(name), "\\", "/")
	if norm == "" {
		return ""
	}
	var candidates []string
	if !strings.Contains(path.Base(norm), ".") {
		for _, ext := range []string{".png", ".bmp", ".jpg", ".jpeg", ".g00"} {
			withExt := norm + ext
			candidates = append(candidates, withExt, "dat/"+withExt, "mask/"+withExt)
		}
	}
	candidates = append(candidates, norm, "dat/"+norm, "mask/"+norm)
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
