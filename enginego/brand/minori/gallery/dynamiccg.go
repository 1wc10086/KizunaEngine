package gallery

import (
	"sort"
	"strings"
)

// DynamicCg 是按游戏封包自动整理出的一张 CG：
// 原图、缩略图和同组差分（含原图本身，原图排第一）。
type DynamicCg struct {
	Name     string
	Thumb    string
	Variants []string
}

// variantBase 把 ev001a01.png 拆成主干与差分字母。
// hasLetter 为 false 表示名字没有 `[a-z]NN` 差分后缀；ok 为 false 表示不是 png。
func variantBase(name string) (base string, letter byte, hasLetter, ok bool) {
	stem, found := strings.CutSuffix(name, ".png")
	if !found {
		return "", 0, false, false
	}
	n := len(stem)
	if n > 3 &&
		stem[n-3] >= 'a' && stem[n-3] <= 'z' &&
		stem[n-2] >= '0' && stem[n-2] <= '9' &&
		stem[n-1] >= '0' && stem[n-1] <= '9' {
		return stem[:n-3], stem[n-3], true, true
	}
	return stem, 0, false, true
}

// thumbTarget 求缩略图条目对应的原图名：`…\thumb\X.png`、`…\cgthumb\X.png`
// （目录名不区分大小写）或根目录下的 `th_X.png`。只认 png。
func thumbTarget(sysName string) (string, bool) {
	low := strings.ReplaceAll(asciiLower(sysName), "/", "\\")
	if !strings.HasSuffix(low, ".png") {
		return "", false
	}
	if i := strings.LastIndexByte(low, '\\'); i >= 0 {
		dir, file := low[:i], low[i+1:]
		last := dir
		if j := strings.LastIndexByte(dir, '\\'); j >= 0 {
			last = dir[j+1:]
		}
		if last == "thumb" || last == "cgthumb" {
			return file, true
		}
		return "", false
	}
	if rest, found := strings.CutPrefix(low, "th_"); found {
		return rest, true
	}
	return "", false
}

// DiscoverDynamicCgs 从 sys 封包的缩略图和 bg 封包的原图整理 CG 鉴赏列表。
//
// 各作品缩略图的放法不同（eden\*、夏空用 cgthumb\，前奏诗用 memories\cg\thumb\，
// ef - the first tale 用 thumb\，the latter tale 用根目录 th_ 前缀），这里统一按
// “缩略图去掉前缀后在 bg 里有同名原图”来认，没有原图的（章节图、回想缩略图）不算 CG。
// 同一主干、只差 `[a-z]NN` 后缀的原图归为一组差分，已有自己缩略图的不重复归组。
func DiscoverDynamicCgs(sysNames, bgNames []string) []DynamicCg {
	bg := make(map[string]struct{}, len(bgNames))
	for _, name := range bgNames {
		bg[asciiLower(name)] = struct{}{}
	}
	thumbs := map[string]string{}
	for _, sysName := range sysNames {
		target, ok := thumbTarget(sysName)
		if !ok {
			continue
		}
		if _, exists := bg[target]; !exists {
			continue
		}
		if _, exists := thumbs[target]; !exists {
			thumbs[target] = asciiLower(sysName)
		}
	}
	thumbKeys := make([]string, 0, len(thumbs))
	for name := range thumbs {
		thumbKeys = append(thumbKeys, name)
	}
	sort.Strings(thumbKeys)

	// 同一主干下的差分：有同字母缩略图的归它，否则归这一主干排第一的缩略图。
	thumbsByBase := map[string][]string{}
	for _, name := range thumbKeys {
		if base, _, _, ok := variantBase(name); ok {
			thumbsByBase[base] = append(thumbsByBase[base], name)
		}
	}
	bgKeys := make([]string, 0, len(bg))
	for name := range bg {
		bgKeys = append(bgKeys, name)
	}
	// 参考实现遍历 HashSet，顺序不定；最终差分都会排序，这里先排序只是为了可复现。
	sort.Strings(bgKeys)
	extra := map[string][]string{}
	for _, name := range bgKeys {
		base, letter, hasLetter, ok := variantBase(name)
		if !ok || !hasLetter {
			continue
		}
		if _, exists := thumbs[name]; exists {
			continue
		}
		candidates := thumbsByBase[base]
		if len(candidates) == 0 {
			continue
		}
		owner := candidates[0]
		for _, candidate := range candidates {
			if _, l, has, _ := variantBase(candidate); has && l == letter {
				owner = candidate
				break
			}
		}
		extra[owner] = append(extra[owner], name)
	}

	out := make([]DynamicCg, 0, len(thumbKeys))
	for _, name := range thumbKeys {
		others := extra[name]
		sort.Strings(others)
		variants := make([]string, 0, 1+len(others))
		variants = append(variants, name)
		variants = append(variants, others...)
		out = append(out, DynamicCg{Name: name, Thumb: thumbs[name], Variants: variants})
	}
	return out
}
