// SPDX-License-Identifier: MPL-2.0

package session

// GLOBAL 的 INTLIST/STRLIST 固定标志表（对应 Rust runtime/forms/int_list.rs 与
// str_list.rs）。
//
// A-F/X/G/Z 是定长的 i32 字存储表，S/M 是定长的字符串表，NAMAE_LOCAL/GLOBAL
// 是定长 702 的名字表。定长表由 Gameexe 的 FLAG.CNT/GLOBAL_FLAG.CNT 决定
// （缺省 1000、上限 10000）；没有配置时原引擎允许访问时在上限内扩容，这里
// 同步保留该兼容行为。数组元素按 BIT/BIT2/BIT4/BIT8/BIT16 选择位宽打包进
// 32 位字，逻辑大小 = 字数 * (32/位宽)。

import (
	"strconv"
	"unicode/utf16"

	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

const (
	flagListDefaultCount = 1000
	flagListMaxCount     = 10000
	// 非定长表的 RESIZE 安全上限：原实现直接按请求分配，Go 侧截断以免恶意
	// 或损坏脚本把内存打爆（实际路由到的表单都是定长表，不走这条路）。
	flagListResizeMax = 1000000
)

// ensureForms 保证表单状态与映射已初始化（裸 hostBridge 也能安全调用）。
func (h *hostBridge) ensureForms() bool {
	if h == nil {
		return false
	}
	if h.forms == nil {
		h.forms = newFormState()
	}
	st := h.forms
	if st.intLists == nil {
		st.intLists = make(map[uint32][]int32, 8)
	}
	if st.strLists == nil {
		st.strLists = make(map[uint32][]string, 8)
	}
	if st.frameActions == nil {
		st.frameActions = make(map[uint32]*frameActionReg, 4)
	}
	if st.frameActionLists == nil {
		st.frameActionLists = make(map[uint32][]*frameActionReg, 4)
	}
	if st.extra == nil {
		st.extra = make(map[string]any, 4)
	}
	return true
}

// flagCountInfo 返回定长标志表长度与是否在 Gameexe 中显式配置。
func (h *hostBridge) flagCountInfo(global bool) (int, bool) {
	if h == nil || h.s == nil || h.s.gameexe == nil {
		return flagListDefaultCount, false
	}
	keys := [2]string{"#FLAG.CNT", "FLAG.CNT"}
	if global {
		keys = [2]string{"#GLOBAL_FLAG.CNT", "GLOBAL_FLAG.CNT"}
	}
	for _, key := range keys {
		if v, ok := h.s.gameexe.GetI64(key); ok && v >= 0 {
			return int(min(v, flagListMaxCount)), true
		}
	}
	return flagListDefaultCount, false
}

func normalizeChainHead(chain []int32) int32 {
	if len(chain) == 0 {
		return 0
	}
	head := chain[0]
	if vm.IsPackedElement(head) {
		return vm.ElementCode(head)
	}
	return head
}

// stripFMGlobalChain 去掉 DispatchForm 已剥离过的 FM_GLOBAL 前缀（防御性）。
func stripFMGlobalChain(chain []int32) []int32 {
	if len(chain) >= 2 && chain[0] == vm.FM_GLOBAL {
		return chain[1:]
	}
	return chain
}

// isListArrayMarker 接受 ElmArray(-1)，也接受元素表中的 ARRAY 码 0。
func isListArrayMarker(code int32) bool {
	return code == vm.ElmArray || code == 0
}

// --- INTLIST ---------------------------------------------------------------

func intListFixedLen(h *hostBridge, formID uint32) (int, bool) {
	switch formID {
	case uint32(vm.ELM_GLOBAL_A), uint32(vm.ELM_GLOBAL_B), uint32(vm.ELM_GLOBAL_C),
		uint32(vm.ELM_GLOBAL_D), uint32(vm.ELM_GLOBAL_E), uint32(vm.ELM_GLOBAL_F),
		uint32(vm.ELM_GLOBAL_X):
		n, _ := h.flagCountInfo(false)
		return n, true
	case uint32(vm.ELM_GLOBAL_G), uint32(vm.ELM_GLOBAL_Z):
		n, _ := h.flagCountInfo(true)
		return n, true
	}
	return 0, false
}

func intListFixedExplicit(h *hostBridge, formID uint32) bool {
	switch formID {
	case uint32(vm.ELM_GLOBAL_A), uint32(vm.ELM_GLOBAL_B), uint32(vm.ELM_GLOBAL_C),
		uint32(vm.ELM_GLOBAL_D), uint32(vm.ELM_GLOBAL_E), uint32(vm.ELM_GLOBAL_F),
		uint32(vm.ELM_GLOBAL_X):
		_, explicit := h.flagCountInfo(false)
		return explicit
	case uint32(vm.ELM_GLOBAL_G), uint32(vm.ELM_GLOBAL_Z):
		_, explicit := h.flagCountInfo(true)
		return explicit
	}
	return false
}

// intListStorage 取字存储并补齐到定长（列表比定长短时补零，与 Rust 一致）。
func (h *hostBridge) intListStorage(formID uint32) []int32 {
	if l, ok := h.forms.intLists[formID]; ok {
		if fixed, isFixed := intListFixedLen(h, formID); isFixed && len(l) < fixed {
			grown := make([]int32, fixed)
			copy(grown, l)
			h.forms.intLists[formID] = grown
			return grown
		}
		return l
	}
	n := 0
	if fixed, isFixed := intListFixedLen(h, formID); isFixed {
		n = fixed
	}
	l := make([]int32, n)
	h.forms.intLists[formID] = l
	return l
}

func (h *hostBridge) storeIntList(formID uint32, l []int32) {
	if l == nil {
		l = make([]int32, 0)
	}
	h.forms.intLists[formID] = l
}

// intListRequiredWords 计算 index 所在位宽需要的字数，非法时返回 -1。
func intListRequiredWords(width int32, index int64) int64 {
	if index < 0 {
		return -1
	}
	switch width {
	case 1, 2, 4, 8, 16, 32:
	default:
		return -1
	}
	// (index+1)*width 可能溢出；超过上限的索引直接判非法，上层按 10000 字封顶。
	if index > (1<<62)/int64(width) {
		return -1
	}
	bits := (uint64(index) + 1) * uint64(width)
	return int64((bits + 31) / 32)
}

// intListEnsureCapacity 在 Gameexe 未显式配置定长时，按 Rust 的兼容策略把
// 存储扩到访问所需字数（封顶 10000 字）。
func (h *hostBridge) intListEnsureCapacity(formID uint32, width int32, index int64) {
	if _, isFixed := intListFixedLen(h, formID); !isFixed || intListFixedExplicit(h, formID) {
		return
	}
	required := intListRequiredWords(width, index)
	if required < 0 || required > flagListMaxCount {
		return
	}
	l := h.intListStorage(formID)
	if int64(len(l)) >= required {
		return
	}
	core.Logf("siglus: extending INTLIST compatibility storage form=%d words=%d->%d", formID, len(l), required)
	grown := make([]int32, required)
	copy(grown, l)
	h.storeIntList(formID, grown)
}

func intListBitLocation(listLen int, width int32, index int64) (word int, shift uint32, ok bool) {
	if index < 0 {
		return 0, 0, false
	}
	switch width {
	case 1, 2, 4, 8, 16, 32:
	default:
		return 0, 0, false
	}
	if index > (1<<62)/int64(width) {
		return 0, 0, false
	}
	bitIndex := uint64(index) * uint64(width)
	w := bitIndex / 32
	if w >= uint64(listLen) {
		return 0, 0, false
	}
	return int(w), uint32(bitIndex % 32), true
}

func intListBitGet(formID uint32, list []int32, width int32, index int64) int64 {
	word, shift, ok := intListBitLocation(len(list), width, index)
	if !ok {
		core.Logf("siglus: INTLIST index out of range form=%d width=%d index=%d words=%d", formID, width, index, len(list))
		return 0
	}
	if width == 32 {
		return int64(list[word])
	}
	mask := (uint32(1) << uint32(width)) - 1
	return int64((uint32(list[word]) >> shift) & mask)
}

func intListBitSet(formID uint32, list []int32, width int32, index int64, value int64) {
	word, shift, ok := intListBitLocation(len(list), width, index)
	if !ok {
		core.Logf("siglus: INTLIST index out of range form=%d width=%d index=%d words=%d", formID, width, index, len(list))
		return
	}
	if width == 32 {
		list[word] = int32(value)
		return
	}
	valueMask := (uint32(1) << uint32(width)) - 1
	fieldMask := valueMask << shift
	raw := uint32(list[word])
	next := (raw &^ fieldMask) | ((uint32(value) & valueMask) << shift)
	list[word] = int32(next)
}

func intListSelectorWidth(op int32) (int32, bool) {
	// ELM_INTLISTREF_BIT* 与 ELM_INTLIST_BIT* 同值，用 if 避免重复 case。
	if op == vm.ELM_INTLIST_BIT || op == vm.ELM_INTLISTREF_BIT {
		return 1, true
	}
	if op == vm.ELM_INTLIST_BIT2 || op == vm.ELM_INTLISTREF_BIT2 {
		return 2, true
	}
	if op == vm.ELM_INTLIST_BIT4 || op == vm.ELM_INTLISTREF_BIT4 {
		return 4, true
	}
	if op == vm.ELM_INTLIST_BIT8 || op == vm.ELM_INTLISTREF_BIT8 {
		return 8, true
	}
	if op == vm.ELM_INTLIST_BIT16 || op == vm.ELM_INTLISTREF_BIT16 {
		return 16, true
	}
	return 32, false
}

type intListTargetKind int

const (
	intListTargetRoot intListTargetKind = iota
	intListTargetIndex
	intListTargetCommand
	intListTargetMalformed
)

type intListTarget struct {
	kind  intListTargetKind
	width int32
	index int64
	op    int32
}

func parseIntListTarget(chain []int32) intListTarget {
	if len(chain) == 0 {
		return intListTarget{kind: intListTargetMalformed}
	}
	if len(chain) == 1 {
		return intListTarget{kind: intListTargetRoot, width: 32}
	}
	pos := 1
	width := int32(32)
	if selected, ok := intListSelectorWidth(chain[pos]); ok {
		width = selected
		pos++
	}
	if pos >= len(chain) {
		return intListTarget{kind: intListTargetRoot, width: width}
	}
	op := chain[pos]
	if isListArrayMarker(op) {
		if pos+1 >= len(chain) {
			return intListTarget{kind: intListTargetMalformed, width: width}
		}
		return intListTarget{kind: intListTargetIndex, width: width, index: int64(chain[pos+1])}
	}
	return intListTarget{kind: intListTargetCommand, width: width, op: op}
}

func resizeIntListWords(list []int32, requested int64) []int32 {
	if requested < 0 {
		requested = 0
	}
	n := int(requested)
	out := make([]int32, n)
	copy(out, list)
	return out
}

// intListCommand 处理 INTLIST 表单（A-F/G/X/Z），chain[0] 即表单 id。
func (h *hostBridge) intListCommand(chain []int32, args []vm.Value, meta vm.CallMeta) bool {
	if !h.ensureForms() {
		return false
	}
	chain = stripFMGlobalChain(chain)
	if len(chain) == 0 {
		h.pushDefault(meta.RetForm)
		return true
	}
	formID := uint32(normalizeChainHead(chain))
	target := parseIntListTarget(chain)

	switch target.kind {
	case intListTargetRoot:
		h.StackPush(vm.IntValue(0))
		return true
	case intListTargetIndex:
		h.intListEnsureCapacity(formID, target.width, target.index)
		list := h.intListStorage(formID)
		if meta.AlID == 1 {
			intListBitSet(formID, list, target.width, target.index, intArg(args, 0))
			h.StackPush(vm.IntValue(0))
		} else {
			h.StackPush(vm.IntValue(intListBitGet(formID, list, target.width, target.index)))
		}
		return true
	case intListTargetCommand:
		switch target.op {
		case vm.ELM_INTLIST_INIT:
			if fixed, isFixed := intListFixedLen(h, formID); isFixed {
				h.storeIntList(formID, make([]int32, fixed))
			} else {
				h.storeIntList(formID, make([]int32, 0))
			}
			h.StackPush(vm.IntValue(0))
		case vm.ELM_INTLIST_RESIZE:
			requested := intArg(args, 0)
			if _, isFixed := intListFixedLen(h, formID); isFixed {
				core.Logf("siglus: INTLIST.RESIZE rejected for fixed list form=%d requested=%d", formID, requested)
			} else if requested > flagListResizeMax {
				core.Logf("siglus: INTLIST.RESIZE request too large form=%d requested=%d", formID, requested)
			} else {
				h.storeIntList(formID, resizeIntListWords(h.intListStorage(formID), requested))
			}
			h.StackPush(vm.IntValue(0))
		case vm.ELM_INTLIST_GET_SIZE:
			list := h.intListStorage(formID)
			perWord := int64(32 / target.width)
			h.StackPush(vm.IntValue(int64(len(list)) * perWord))
		case vm.ELM_INTLIST_CLEAR:
			start := intArg(args, 0)
			end := start
			if len(args) > 1 {
				end = intArg(args, 1)
			}
			var value int64
			if meta.AlID != 0 {
				value = intArg(args, 2)
			}
			if start <= end {
				h.intListEnsureCapacity(formID, target.width, end)
				list := h.intListStorage(formID)
				// 字面范围外的写在 Rust 里是逐项 no-op，这里直接夹到实际可写范围。
				effectiveStart := max(start, 0)
				maxIndex := int64(len(list))*(int64(32/target.width)) - 1
				effectiveEnd := min(end, maxIndex)
				for index := effectiveStart; index <= effectiveEnd; index++ {
					intListBitSet(formID, list, target.width, index, value)
					if index == effectiveEnd {
						break
					}
				}
			}
			h.StackPush(vm.IntValue(0))
		case vm.ELM_INTLIST_SETS:
			start := intArg(args, 0)
			if len(args) >= 2 {
				h.intListEnsureCapacity(formID, target.width, start+int64(len(args)-2))
			}
			list := h.intListStorage(formID)
			for offset := range args[1:] {
				index := start + int64(offset)
				if index < start {
					break // 加法溢出，后续索引无意义
				}
				intListBitSet(formID, list, target.width, index, intArg(args, offset+1))
			}
			h.StackPush(vm.IntValue(0))
		default:
			core.Logf("siglus: unsupported INTLIST command form=%d op=%d width=%d", formID, target.op, target.width)
			h.StackPush(vm.IntValue(0))
		}
		return true
	default:
		core.Logf("siglus: malformed INTLIST element chain form=%d chain=%v", formID, chain)
		h.pushDefault(meta.RetForm)
		return true
	}
}

// --- STRLIST ---------------------------------------------------------------

func strListFixedLen(h *hostBridge, formID uint32) (int, bool) {
	switch formID {
	case uint32(vm.ELM_GLOBAL_S):
		n, _ := h.flagCountInfo(false)
		return n, true
	case uint32(vm.ELM_GLOBAL_M):
		n, _ := h.flagCountInfo(true)
		return n, true
	case uint32(vm.ELM_GLOBAL_NAMAE_LOCAL), uint32(vm.ELM_GLOBAL_NAMAE_GLOBAL):
		return 26 + 26*26, true
	}
	return 0, false
}

func strListFixedExplicit(h *hostBridge, formID uint32) bool {
	switch formID {
	case uint32(vm.ELM_GLOBAL_S):
		_, explicit := h.flagCountInfo(false)
		return explicit
	case uint32(vm.ELM_GLOBAL_M):
		_, explicit := h.flagCountInfo(true)
		return explicit
	default:
		// NAMAE 两表定长恒定，从不扩容（与 Rust fixed_count_is_explicit 一致）。
		if _, isFixed := strListFixedLen(h, formID); isFixed {
			return true
		}
		return false
	}
}

func (h *hostBridge) strListStorage(formID uint32) []string {
	if l, ok := h.forms.strLists[formID]; ok {
		if fixed, isFixed := strListFixedLen(h, formID); isFixed && len(l) < fixed {
			grown := make([]string, fixed)
			copy(grown, l)
			h.forms.strLists[formID] = grown
			return grown
		}
		return l
	}
	n := 0
	if fixed, isFixed := strListFixedLen(h, formID); isFixed {
		n = fixed
	}
	l := make([]string, n)
	h.forms.strLists[formID] = l
	return l
}

func (h *hostBridge) storeStrList(formID uint32, l []string) {
	if l == nil {
		l = make([]string, 0)
	}
	h.forms.strLists[formID] = l
}

func (h *hostBridge) strListEnsureCapacity(formID uint32, index int64) {
	if index < 0 || index >= flagListMaxCount {
		return
	}
	if _, isFixed := strListFixedLen(h, formID); !isFixed || strListFixedExplicit(h, formID) {
		return
	}
	l := h.strListStorage(formID)
	if int64(len(l)) <= index {
		core.Logf("siglus: extending STRLIST compatibility storage form=%d size=%d->%d", formID, len(l), index+1)
		grown := make([]string, index+1)
		copy(grown, l)
		h.storeStrList(formID, grown)
	}
}

// --- 字符串语义助手（UTF-16 码元计数，与 Rust string_semantics 对齐） ----

func utf16UnitsOfStr(s string) []uint16 {
	if s == "" {
		return nil
	}
	return utf16.Encode([]rune(s))
}

func decodeUTF16Units(units []uint16) string {
	if len(units) == 0 {
		return ""
	}
	return string(utf16.Decode(units))
}

func utf16SliceOfStr(s string, start, length int, hasLen bool) string {
	units := utf16UnitsOfStr(s)
	if start < 0 {
		start = 0
	}
	if start >= len(units) {
		return ""
	}
	end := len(units)
	if hasLen {
		end = start + length
		if end < start {
			end = start
		}
		if end > len(units) {
			end = len(units)
		}
	}
	return decodeUTF16Units(units[start:end])
}

func asciiCaseOfStr(s string, upper bool) string {
	b := []byte(s)
	changed := false
	for i, c := range b {
		if upper && c >= 'a' && c <= 'z' {
			b[i] = c - ('a' - 'A')
			changed = true
		} else if !upper && c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
			changed = true
		}
	}
	if !changed {
		return s
	}
	return string(b)
}

func displayWidthCharOfStr(r rune) int {
	// 原引擎按 CP932 宽度分类：ASCII、¥、‾、半角片假名为 1，其余为 2。
	if r < 0x80 || r == 0x00A5 || r == 0x203E || (r >= 0xFF61 && r <= 0xFF9F) {
		return 1
	}
	return 2
}

func displayWidthOfStr(s string) int {
	w := 0
	for _, r := range s {
		w += displayWidthCharOfStr(r)
	}
	return w
}

func leftByDisplayWidthOfStr(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	width := 0
	for i, r := range s {
		w := displayWidthCharOfStr(r)
		if width+w > limit {
			return s[:i]
		}
		width += w
	}
	return s
}

func rightByDisplayWidthOfStr(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(s)
	width := 0
	start := len(runes)
	for i := len(runes) - 1; i >= 0; i-- {
		w := displayWidthCharOfStr(runes[i])
		if width+w > limit {
			break
		}
		width += w
		start = i
	}
	return string(runes[start:])
}

func midByDisplayWidthOfStr(s string, startW, lenW int, hasLen bool) string {
	if startW < 0 {
		startW = 0
	}
	width := 0
	endW := 0
	if hasLen {
		endW = startW + lenW
	}
	var out []rune
	for _, r := range s {
		w := displayWidthCharOfStr(r)
		if width >= startW {
			width += w
			if hasLen && width > endW {
				break
			}
			out = append(out, r)
		} else {
			width += w
		}
	}
	return string(out)
}

func foldASCIIUnit(u uint16) uint16 {
	if u >= 'A' && u <= 'Z' {
		return u + ('a' - 'A')
	}
	return u
}

// searchUTF16OfStr 在 UTF-16 码元上做 ASCII 大小写不敏感搜索，返回码元下标。
func searchUTF16OfStr(haystack, needle string, last bool) int64 {
	hay := utf16UnitsOfStr(haystack)
	ndl := utf16UnitsOfStr(needle)
	if len(ndl) == 0 {
		// Rust find("")==0、rfind("")==末尾，下标以码元计。
		if last {
			return int64(len(hay))
		}
		return 0
	}
	if len(ndl) > len(hay) {
		return -1
	}
	if last {
		for i := len(hay) - len(ndl); i >= 0; i-- {
			match := true
			for j := range ndl {
				if foldASCIIUnit(hay[i+j]) != foldASCIIUnit(ndl[j]) {
					match = false
					break
				}
			}
			if match {
				return int64(i)
			}
		}
		return -1
	}
	for i := 0; i+len(ndl) <= len(hay); i++ {
		match := true
		for j := range ndl {
			if foldASCIIUnit(hay[i+j]) != foldASCIIUnit(ndl[j]) {
				match = false
				break
			}
		}
		if match {
			return int64(i)
		}
	}
	return -1
}

func strListNonNegArg(args []vm.Value, index int) int {
	v := intArg(args, index)
	if v < 0 {
		return 0
	}
	// 32 位平台（如 armeabi-v7a，int 为 32 位）上 1<<62 会溢出 int，
	// 按目标 int 宽度截断上限（与 64 位平台的 1<<62 语义一致：封顶不溢出）。
	const maxInt = int64(^uint(0) >> 1)
	limit := int64(1 << 62)
	if limit > maxInt {
		limit = maxInt
	}
	if v > limit {
		return int(limit)
	}
	return int(v)
}

// executeStrListOp 执行 STRLIST 元素上的字符串子操作（Rust execute_str_op）。
func executeStrListOp(current string, op int32, params []vm.Value, alID int64) vm.Value {
	switch op {
	case vm.StropUpper:
		return vm.StrValue(asciiCaseOfStr(current, true))
	case vm.StropLower:
		return vm.StrValue(asciiCaseOfStr(current, false))
	case vm.StropCnt:
		return vm.IntValue(int64(len(utf16UnitsOfStr(current))))
	case vm.StropLen:
		return vm.IntValue(int64(displayWidthOfStr(current)))
	case vm.StropLeft:
		return vm.StrValue(utf16SliceOfStr(current, 0, strListNonNegArg(params, 0), true))
	case vm.StropLeftLen:
		return vm.StrValue(leftByDisplayWidthOfStr(current, strListNonNegArg(params, 0)))
	case vm.StropRight:
		n := strListNonNegArg(params, 0)
		total := len(utf16UnitsOfStr(current))
		start := total - n
		if start < 0 {
			start = 0
		}
		return vm.StrValue(utf16SliceOfStr(current, start, 0, false))
	case vm.StropRightLen:
		return vm.StrValue(rightByDisplayWidthOfStr(current, strListNonNegArg(params, 0)))
	case vm.StropMid:
		start := strListNonNegArg(params, 0)
		if alID == 0 || len(params) <= 1 {
			return vm.StrValue(utf16SliceOfStr(current, start, 0, false))
		}
		return vm.StrValue(utf16SliceOfStr(current, start, strListNonNegArg(params, 1), true))
	case vm.StropMidLen:
		start := strListNonNegArg(params, 0)
		hasLen := alID != 0 && len(params) > 1
		length := 0
		if hasLen {
			length = strListNonNegArg(params, 1)
		}
		return vm.StrValue(midByDisplayWidthOfStr(current, start, length, hasLen))
	case vm.StropSearch:
		return vm.IntValue(searchUTF16OfStr(current, stringArg(params, 0), false))
	case vm.StropSearchLast:
		return vm.IntValue(searchUTF16OfStr(current, stringArg(params, 0), true))
	case vm.StropGetCode:
		pos := intArg(params, 0)
		units := utf16UnitsOfStr(current)
		if pos >= 0 && pos < int64(len(units)) {
			return vm.IntValue(int64(units[pos]))
		}
		return vm.IntValue(-1)
	case vm.StropTonum:
		// Rust 的 parse::<i64>()：严格全串，无空白容忍，失败为 0。
		v, err := strconv.ParseInt(current, 10, 64)
		if err != nil {
			return vm.IntValue(0)
		}
		return vm.IntValue(v)
	default:
		core.Logf("siglus: unsupported STR command in STRLIST element op=%d", op)
		return vm.StrValue(current)
	}
}

// strListCommand 处理 STRLIST 表单（S/M/NAMAE_LOCAL/NAMAE_GLOBAL）。
func (h *hostBridge) strListCommand(chain []int32, args []vm.Value, meta vm.CallMeta) bool {
	if !h.ensureForms() {
		return false
	}
	chain = stripFMGlobalChain(chain)
	if len(chain) == 0 {
		h.pushDefault(meta.RetForm)
		return true
	}
	formID := uint32(normalizeChainHead(chain))
	retForm := meta.RetForm

	// 元素形态：[form, ARRAY, index] 或 [form, ARRAY, index, strOp]。
	if len(chain) >= 3 && isListArrayMarker(chain[1]) {
		index := int64(chain[2])
		if index < 0 {
			core.Logf("siglus: STRLIST index out of range form=%d index=%d", formID, index)
			h.pushDefault(retForm)
			return true
		}
		h.strListEnsureCapacity(formID, index)
		list := h.strListStorage(formID)
		if index >= int64(len(list)) {
			core.Logf("siglus: STRLIST index out of range form=%d index=%d size=%d", formID, index, len(list))
			h.pushDefault(retForm)
			return true
		}
		if len(chain) == 3 {
			if meta.AlID == 1 {
				list[index] = stringArg(args, 0)
				h.StackPush(vm.IntValue(0))
			} else {
				h.StackPush(vm.StrValue(list[index]))
			}
			return true
		}
		current := list[index]
		h.StackPush(executeStrListOp(current, chain[3], args, meta.AlID))
		return true
	}

	// 命令形态：[form, op]。
	if len(chain) >= 2 {
		switch chain[1] {
		case vm.ELM_STRLIST_INIT:
			if fixed, isFixed := strListFixedLen(h, formID); isFixed {
				h.storeStrList(formID, make([]string, fixed))
			} else {
				h.storeStrList(formID, make([]string, 0))
			}
			h.StackPush(vm.IntValue(0))
			return true
		case vm.ELM_STRLIST_RESIZE:
			if _, isFixed := strListFixedLen(h, formID); isFixed {
				core.Logf("siglus: STRLIST.RESIZE rejected for fixed list form=%d requested=%d", formID, intArg(args, 0))
			} else if requested := intArg(args, 0); requested > flagListResizeMax {
				core.Logf("siglus: STRLIST.RESIZE request too large form=%d requested=%d", formID, requested)
			} else {
				n := strListNonNegArg(args, 0)
				list := h.strListStorage(formID)
				grown := make([]string, n)
				copy(grown, list)
				h.storeStrList(formID, grown)
			}
			h.StackPush(vm.IntValue(0))
			return true
		case vm.ELM_STRLIST_GET_SIZE:
			h.StackPush(vm.IntValue(int64(len(h.strListStorage(formID)))))
			return true
		case vm.ELM_STRLIST_SETS:
			// 原 tnm_command_proc_str_list 未实现 SETS（与 Rust 一致仅推 0）。
			core.Logf("siglus: STRLIST.SETS unsupported form=%d", formID)
			h.StackPush(vm.IntValue(0))
			return true
		default:
			core.Logf("siglus: unsupported STRLIST command form=%d op=%d", formID, chain[1])
		}
	}

	h.pushDefault(retForm)
	return true
}
