package classic

import "strings"

// 瀬里奈 的结局全局通过名字读写六个跨周目的 DWORD。它们在
// env.ini 的选项与 CG 位图之间，不能跟着普通存档回滚。
const serinaFlags = 0x4c559c - 0x4c5518

// Magical Witch Academy 沿用相同的脚本字段名，但环境块少了三个 DWORD。
func (c *catalog) endingBase() int {
	switch c.cg {
	case 0x4a43b8:
		return 0x78
	case 0x4a9618:
		return serinaFlags
	}
	return 0
}

const onnaFlags = 0x3c

func (c *catalog) bonusEnabled() bool {
	switch c.cg {
	case 0x42da48:
		// 初回版 sub_41b4d0 检查四个不连续的结局字段。
		for _, off := range [...]int{0x6c, 0x7c, 0x80, 0x84} {
			if c.onnaGlobals[(off-onnaFlags)/4] != 1 {
				return false
			}
		}
	case 0x4a43b8:
		// 原版 sub_43c650 直接求和六个 DWORD 并判断总和 == 6（不逐位限制 0/1）。
		var sum int32
		for _, flag := range c.endings {
			sum += flag
		}
		if sum != 6 {
			return false
		}
	}
	return true
}

var endingKeys = [...]string{"serinatrue", "serinabad", "yukina", "takakotrue", "takakobad", "trueend"}

// endingFlag 处理 ADV 0x56（x=mode：1 读全局到变量、0 把 d[2] 写入全局）。
// Serina 与 DVD 虽然同名六项，但地址表不同；读写统一用 endingKeys 下标 j，
// 避免 C 的 TakakoTrue/Bad 顺序与表顺序差异造成错位。
func (s *Session) endingFlag(mode int, d []byte, name string) {
	c := s.book
	if c == nil || len(d) < 3 || (c.endingBase() == 0 && c.cg != 0x49aa80) {
		return
	}
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return
	}
	for j, k := range endingKeys {
		if name != k {
			continue
		}
		if mode == 1 {
			dst := int(int16(word(d[0:2])))
			if s.vars == nil {
				s.vars = make(map[int]int32)
			}
			if c.endingBase() != 0 {
				s.vars[dst] = c.endings[j]
			} else {
				s.vars[dst] = c.dvdGlobals[0x4b2714+j*4]
			}
			return
		}
		if mode == 0 && s.parent == nil {
			val := int32(d[2])
			if c.endingBase() != 0 {
				prev := c.endings[j]
				c.endings[j] = val
				// 只有首次达成（值变 1）才写进度；非 1 值只改内存，不污染 env。
				if val == 1 && prev != 1 && s.parent == nil && !c.invalidEndings {
					c.mark(c.endingBase(), j)
				}
			} else {

				if c.dvdGlobals == nil {
					c.dvdGlobals = make(map[int]int32)
				}
				c.dvdSet(0x4b2714+j*4, val)
			}
		}
		return
	}
}

func (c *catalog) loadRouteFlags(raw []byte) {
	if c.cg == 0x49c158 || c.cg == 0x4a8790 {
		lo, hi := 0xe8, 0x130
		if c.cg == 0x4a8790 {
			lo, hi = 0xe4, 0x144
		}
		c.railFlags = make(map[int]bool)
		for off := lo; off < hi && off+4 <= len(raw); off += 4 {
			if num(raw[off:]) == 1 {
				c.railFlags[off] = true
			}
		}
	}
	switch c.cg {
	case 0x46c0a0:
		for i := range c.cafeGlobals {
			off := cafeGlobalsBase + i*4
			if off+4 <= len(raw) {
				c.cafeGlobals[i] = int32(num(raw[off:]))
			}
		}
	case 0x42da48:
		if len(raw) >= onnaFlags+4*len(c.onnaGlobals) {
			for j := range c.onnaGlobals {
				c.onnaGlobals[j] = int32(num(raw[onnaFlags+4*j:]))
			}
		}
	case 0x4a9618, 0x4a43b8:
		for j := range c.endings {
			off := c.endingBase() + j*4
			if off < 0 || off+4 > len(raw) {
				c.invalidEndings = true
				return
			}
			c.endings[j] = int32(num(raw[off:]))
		}
	case 0x49aa80:
		c.dvdGlobals = make(map[int]int32)
		for off := 0; off+4 <= len(raw) && off < 0x1410; off += 4 {
			if dvdField(dvdEnvBase + off) {
				c.dvdGlobals[dvdEnvBase+off] = int32(num(raw[off:]))
			}
		}
		c.dvdTitles()
	}
}
