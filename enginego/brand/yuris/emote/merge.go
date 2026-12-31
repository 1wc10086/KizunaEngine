// SPDX-License-Identifier: MPL-2.0

package emote

import (
	"fmt"
)

// MergeDocuments 把多份 PSB 按 Rust from_psb_sources 的语义合并为一份：
// Siglus 的 CREATE_EMOTE 常用 body|head|common 三件套，每份自带 source 表、
// 纹理资源与 easing 表，层引用只在单文件内成立。合并规则（与 Rust 一一对应）：
//   - 同名 source 改名（name@1、name@2…），并改写该文件内所有 src 引用——
//     否则后文件的 tex 表覆盖先文件的，每层 icon 全错位。
//   - 纹理资源索引整体重基（ResourceRef 与 texture 的 pixel/data/resource
//     整数索引 += 已合并资源数）；ExtraResourceRef 同样重基（本包 Document
//     无 extra 表存储，图集解码侧对 ExtraResourceRef 的既有限制不变）。
//   - easing 表追加，ccc/acc/zcc/scc/occ/wcc 非负整数索引重基。
//   - root 合并：object 按深度 2 合字典、source 按深度 0 覆盖、easing 追加、
//     其余键非 nil 覆盖；帧/参数列表绝不拼接（索引是 motion 本地的）。
func MergeDocuments(base *Document, nexts ...*Document) (*Document, error) {
	if base == nil {
		return nil, fmt.Errorf("emote: merge base is nil")
	}
	out := &Document{
		Root:      cloneValue(base.Root).(map[string]any),
		Resources: append([][]byte(nil), base.Resources...),
		Version:   base.Version, Flags: base.Flags,
	}
	for _, next := range nexts {
		if next == nil {
			continue
		}
		if err := out.appendDocument(next); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (d *Document) appendDocument(next *Document) error {
	resourceBase := uint32(len(d.Resources))
	easingBase := int64(0)
	if list, ok := d.Root["easing"].([]any); ok {
		easingBase = int64(len(list))
	}
	nextRoot := cloneValue(next.Root).(map[string]any)
	renameCollidingSources(d.Root, nextRoot)
	rebaseTextureIndices(nextRoot, resourceBase)
	if err := rebaseReferences(nextRoot, resourceBase, easingBase); err != nil {
		return err
	}
	mergeRootMaps(d.Root, nextRoot)
	d.Resources = append(d.Resources, next.Resources...)
	return nil
}

func cloneValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		m := make(map[string]any, len(t))
		for k, e := range t {
			m[k] = cloneValue(e)
		}
		return m
	case []any:
		s := make([]any, len(t))
		for i, e := range t {
			s[i] = cloneValue(e)
		}
		return s
	default:
		return v
	}
}

func renameCollidingSources(root, nextRoot map[string]any) {
	existing, ok := root["source"].(map[string]any)
	if !ok {
		return
	}
	sources, ok := nextRoot["source"].(map[string]any)
	if !ok {
		return
	}
	renamed := make(map[string]string)
	for name, def := range sources {
		if _, clash := existing[name]; !clash {
			continue
		}
		unique := ""
		for n := 1; ; n++ {
			cand := fmt.Sprintf("%s@%d", name, n)
			if _, taken := existing[cand]; taken {
				continue
			}
			if _, taken := sources[cand]; taken {
				continue
			}
			unique = cand
			break
		}
		delete(sources, name)
		sources[unique] = def
		renamed[name] = unique
	}
	if len(renamed) > 0 {
		renameSourceRefs(nextRoot, renamed)
	}
}

func renameSourceRefs(v any, renamed map[string]string) {
	switch t := v.(type) {
	case map[string]any:
		for key, e := range t {
			if key == "src" {
				if s, ok := e.(string); ok {
					if repl, hit := renamed[s]; hit {
						t[key] = repl
						continue
					}
				}
			}
			renameSourceRefs(e, renamed)
		}
	case []any:
		for _, e := range t {
			renameSourceRefs(e, renamed)
		}
	}
}

func rebaseTextureIndices(root map[string]any, base uint32) {
	sources, ok := root["source"].(map[string]any)
	if !ok {
		return
	}
	for _, def := range sources {
		m, ok := def.(map[string]any)
		if !ok {
			continue
		}
		tex, ok := m["texture"].(map[string]any)
		if !ok {
			continue
		}
		for _, name := range []string{"pixel", "data", "resource"} {
			if idx, ok := tex[name].(int64); ok {
				if idx < 0 {
					continue
				}
				v := uint64(idx) + uint64(base)
				if v > uint64(^uint32(0)) {
					continue
				}
				tex[name] = int64(uint32(v))
			}
		}
	}
}

var easingIndexFields = map[string]bool{
	"ccc": true, "acc": true, "zcc": true, "scc": true, "occ": true, "wcc": true,
}

// rebaseReferences 递归重基：ResourceRef/ExtraResourceRef += resourceBase，
// easing 索引字段（ccc 等）非负整数 += easingBase。map 与切片同等处理
// （引用可直持在 map 值槽或切片元素里，两种位置都要回写）。
func rebaseReferences(v any, resourceBase uint32, easingBase int64) error {
	switch t := v.(type) {
	case map[string]any:
		for key, e := range t {
			switch ref := e.(type) {
			case ResourceRef:
				t[key] = ResourceRef(uint32(ref) + resourceBase)
				continue
			case ExtraResourceRef:
				t[key] = ExtraResourceRef(uint32(ref) + resourceBase)
				continue
			}
			// Siglus meshCombinator 的 rawMeshList 若为普通整数索引（非
			// ResourceRef），同样按纹理整数索引口径重基；ResourceRef 形态
			// 已在上方分支处理。
			if key == "rawMeshList" {
				if idx, ok := e.(int64); ok && idx >= 0 && uint64(idx)+uint64(resourceBase) <= uint64(^uint32(0)) {
					t[key] = idx + int64(resourceBase)
					continue
				}
			}
			if easingIndexFields[key] {
				if idx, ok := e.(int64); ok && idx >= 0 {
					t[key] = idx + easingBase
					continue
				}
			}
			if err := rebaseReferences(e, resourceBase, easingBase); err != nil {
				return err
			}
		}
	case []any:
		for i, e := range t {
			switch ref := e.(type) {
			case ResourceRef:
				t[i] = ResourceRef(uint32(ref) + resourceBase)
			case ExtraResourceRef:
				t[i] = ExtraResourceRef(uint32(ref) + resourceBase)
			default:
				if err := rebaseReferences(e, resourceBase, easingBase); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func mergeRootMaps(root, next map[string]any) {
	for name, value := range next {
		switch name {
		case "object":
			mergeDictionary(root, name, value, 2)
		case "source":
			mergeDictionary(root, name, value, 0)
		case "easing":
			cur, _ := root[name].([]any)
			added, _ := value.([]any)
			root[name] = append(cur, added...)
			if _, isList := value.([]any); !isList && value != nil {
				root[name] = value
			}
		default:
			if value != nil {
				root[name] = value
			}
		}
	}
}

func mergeDictionary(root map[string]any, name string, value any, depth int) {
	dst, _ := root[name].(map[string]any)
	if dst == nil {
		dst = make(map[string]any)
		root[name] = dst
	}
	src, _ := value.(map[string]any)
	mergeMapsDepth(dst, src, depth)
}

func mergeMapsDepth(dst, src map[string]any, depth int) {
	for k, v := range src {
		if depth > 0 {
			if dm, ok := dst[k].(map[string]any); ok {
				if sm, ok := v.(map[string]any); ok {
					mergeMapsDepth(dm, sm, depth-1)
					continue
				}
			}
		}
		dst[k] = v
	}
}
