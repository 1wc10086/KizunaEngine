package classic

import (
	"bytes"
	"sort"
	"strconv"
	"strings"
)

type voiceList struct {
	adv      advVoiceBank
	labels   []string
	prefixes map[string]string
	other    string
	// 旧语音映射：狂淫学園(0x4fc130, 7 组)与耻辱诊察室(0x519620, 8 组)的
	// voi_old.arc 文件名空间与 voi_new.arc 完全不同（如 syou0175->a_k_001、
	// kyou0000->a01_0001），原版 sub_406c80/sub_406cbc 按角色组号查静态表把
	// 新语音文件名映射为旧语音文件名。key 为无扩展名小写新名，value 为旧名。
	oldMaps map[int]map[string]string
	oldKeys map[int][]string // 各组排序后的 newBase 键，保证试听取样确定性
}

// 原版按语音文件的角色前缀分组。姓名框可能显示问号、昵称或复数说话人，
// 因而不能仅用显示文本决定某个语音是否静音。
func (s *Session) readVoices(p program) {
	var a uint32
	var stride, count int
	offset := uint32(8)
	switch s.book.cg {
	case 0x4e65f8:
		a, stride, count = 0x4ec56c, 20, 5
	case 0x4fd300:
		a, stride, count = 0x50134c, 20, 7
	case 0x51a3e0:
		a, stride, count = 0x51cad4, 20, 8
	case 0x49ed18:
		a, stride, count = 0x4a7560, 12, 6
		offset = 4
	case 0x4cc410:
		a, stride, count = 0x4d0274, 16, 7
	case 0x4d7b50:
		a, stride, count = 0x4dd064, 20, 5
	default:
		s.readADVVoices(p)
		return
	}
	v := voiceList{prefixes: map[string]string{}}
	for j := 0; j < count; j++ {
		pos := a + uint32(j*stride)
		label := p.name(pos - offset)
		if label == "" {
			return
		}
		v.labels = append(v.labels, label)
		if label == "その他" {
			v.other = label
			continue
		}
		prefix := p.name(pos)
		if prefix == "" {
			return
		}
		v.prefixes[prefix] = label
	}
	s.voices = v
}
func (s *Session) voiceKey(speaker, clip string) string {
	if len(s.voices.labels) == 0 {
		return speaker
	}
	if s.voices.adv.offset != 0 {
		if len(clip) >= 3 {
			if label := s.voices.prefixes[strings.ToLower(clip[:3])]; label != "" {
				return label
			}
		}
		return speaker
	}
	prefix := strings.ToLower(clip)
	if j := strings.IndexAny(clip, "0123456789"); j >= 0 {
		prefix = prefix[:j]
	}
	if key := s.voices.prefixes[prefix]; key != "" {
		return key
	}
	if s.voices.other != "" {
		return s.voices.other
	}
	return speaker
}

// 试听只投递一次语音事件，不保留在当前对白重播目标里。静音、音轨关闭
// 或音量已被拉到 -10000 时直接拒绝，避免静音角色仍被播放器收到事件。
func (s *Session) voicePreviewMuted(speaker, clip string) bool {
	name := s.voiceKey(speaker, clip)
	if s.muted[name] {
		return true
	}
	if s.panel.page == "settings" {
		if s.panel.options.muted[name] || s.panel.draft.disabled[2] || s.panel.draft.db[2] <= -10000 {
			return true
		}
		return false
	}
	return s.disabled[2] || s.db[2] <= -10000
}

func (s *Session) previewVoice(speaker, clip string) {
	if clip == "" || s.voicePreviewMuted(speaker, clip) {
		return
	}
	current := s.clip
	s.queue(2, clip)
	s.clip = current
}

// 角色表只保存前三字节前缀；在匹配的语音包中找同前缀的第一条作为试听样本。
// 新旧包顺序不同，从而让 per-character 新旧切换立即在试听上生效。
func (s *Session) roleVoiceClip(index int, old bool) string {
	labels := s.speakerNames()
	if index < 0 || index >= len(labels) {
		return ""
	}
	label := labels[index]
	prefix := ""
	for p, l := range s.voices.prefixes {
		if l == label {
			prefix = strings.ToLower(p)
			break
		}
	}
	if prefix == "" {
		return ""
	}
	// 双包命名空间不同的作品优先从映射表选一条属于该角色前缀的映射对，
	// 旧试听直接返回旧语音基名（在 voi_old 中查找），避免用新前缀去旧包搜不到而回退成同一文件。
	if old && index < len(s.voices.oldKeys) {
		keys := s.voices.oldKeys[index]
		m := s.voices.oldMaps[index]
		pick := func(onlyPrefix bool) string {
			for _, nb := range keys {
				if onlyPrefix && prefix != "" && !strings.HasPrefix(nb, prefix) {
					continue
				}
				ob := m[nb]
				if s.hasVoiceGroupEntry(ob, "voi_old") {
					return ob
				}
			}
			return ""
		}
		if c := pick(true); c != "" {
			return c
		}
		if c := pick(false); c != "" {
			return c
		}
	}
	keys := []string{"voi", "voi_new", "vo1", "voi_old", "vo2", "vo3", "vo4", "vo5"}
	if old {
		keys = []string{"voi_old", "vo2", "vo3", "vo4", "vo5", "voi", "voi_new", "vo1"}
	}
	for _, k := range keys {
		if a := s.arcs[k]; a != nil {
			names := append([]string(nil), a.Names()...)
			sort.Strings(names)
			for _, name := range names {
				if strings.HasPrefix(strings.ToLower(name), prefix) {
					return name
				}
			}
		}
	}
	if s.vfs != nil {
		names := append([]string(nil), s.vfs.Names()...)
		sort.Strings(names)
		for _, name := range names {
			if strings.HasPrefix(strings.ToLower(name), prefix) {
				return name
			}
		}
	}
	return ""
}

// voicePackGroups 供 audio.audioPath 在旧/新语音包同名时选择优先资源组。
func (s *Session) voicePackGroups(old bool) []string {
	if old {
		return []string{"voi_old", "vo2", "vo3", "vo4", "vo5", "voi", "voi_new", "vo1"}
	}
	return []string{"voi", "voi_new", "vo1", "voi_old", "vo2", "vo3", "vo4", "vo5"}
}

func (s *Session) voicePackOrder(label string) []string {
	return s.voicePackGroups(s.voiceOldForLabel(label, false))
}

// voiceOldForLabel 查询角色当前是否使用旧语音；试听预览在设置窗口内使用
// 尚未按 OK 落盘的草稿 oldVoice，使切换「旧」后立即听到效果，正篇只用已生效值。
func (s *Session) voiceOldForLabel(label string, preview bool) bool {
	if preview && s.panel.page == "settings" {
		for i, name := range s.voices.labels {
			if name == label && i < len(s.panel.options.oldVoice) {
				return s.panel.options.oldVoice[i]
			}
		}
	}
	for i, name := range s.voices.labels {
		if name == label && i < len(s.oldVoice) {
			return s.oldVoice[i]
		}
	}
	return false
}

func voiceTableU32(p program, addr uint32) uint32 {
	b := p.at(addr)
	if len(b) < 4 {
		return 0
	}
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
}

func voiceTableStr(p program, addr uint32) string {
	if addr == 0 {
		return ""
	}
	b := p.at(addr)
	if len(b) == 0 {
		return ""
	}
	b = b[:min(96, len(b))]
	n := bytes.IndexByte(b, 0)
	if n < 0 {
		return ""
	}
	return strings.ToLower(string(b[:n]))
}

func voiceBaseName(name string) string {
	if i := strings.LastIndexAny(name, "/\\"); i >= 0 {
		name = name[i+1:]
	}
	name = strings.ToLower(name)
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		name = name[:i]
	}
	return name
}

// readOldVoiceMaps 从 EXE 静态映射表读取「角色组 -> (新语音名, 旧语音名)」。
// 原版 sub_406c80（狂淫学園）/sub_406cbc（耻辱诊察室）以 a1 为组号 0..N-1，
// 查 [ptrTable + 4*a1] 指向的 {newName, oldName} 8 字节对数组（p1==NULL 终止），
// 命中且 p2!=NULL 时把输出设为旧名并使用 voi_old.arc（返回 0），否则保持原名/新包（返回 1）。
// 表内顺序与 readVoices 的 0x501340（stride 20，7 项）/0x51cad4（stride 20，8 项）组序一致。
func (s *Session) readOldVoiceMaps(p program) {
	var ptrTable uint32
	var count int
	switch s.book.cg {
	case 0x4fd300:
		ptrTable, count = 0x4fc130, 7
	case 0x51a3e0:
		ptrTable, count = 0x519620, 8
	default:
		return
	}
	s.voices.oldMaps = make(map[int]map[string]string, count)
	s.voices.oldKeys = make(map[int][]string, count)
	for g := 0; g < count; g++ {
		rowPtr := voiceTableU32(p, ptrTable+uint32(4*g))
		if rowPtr == 0 {
			continue
		}
		m := map[string]string{}
		var keys []string
		for i := uint32(0); i < 12000; i++ {
			p1 := voiceTableU32(p, rowPtr+i*8)
			if p1 == 0 {
				break
			}
			p2 := voiceTableU32(p, rowPtr+i*8+4)
			if p2 == 0 {
				continue
			}
			nb, ob := voiceBaseName(voiceTableStr(p, p1)), voiceBaseName(voiceTableStr(p, p2))
			if nb == "" || ob == "" {
				continue
			}
			m[nb] = ob
			keys = append(keys, nb)
		}
		if len(m) > 0 {
			sort.Strings(keys)
			s.voices.oldMaps[g] = m
			s.voices.oldKeys[g] = keys
		}
	}
}

// hasVoiceGroupEntry 判断无扩展名语音文件是否存在于指定 ARC 组（兼容 VFS 与目录 ARC）。
func (s *Session) hasVoiceGroupEntry(base, group string) bool {
	if s.vfs != nil {
		for _, ext := range []string{".ogg", ".wav"} {
			if s.vfs.HasEntry(group+".arc", base+ext) {
				return true
			}
		}
		return false
	}
	if a := s.arcs[group]; a != nil {
		return a.Has(base+".ogg") || a.Has(base+".wav") || a.Has(base+".voi")
	}
	return false
}

func (s *Session) previewRoleVoice(index int, old bool) {
	labels := s.speakerNames()
	if index < 0 || index >= len(labels) {
		index = 0
	}
	if index >= len(labels) {
		return
	}
	name := labels[index]
	clip := s.roleVoiceClip(index, old)
	if clip == "" {
		// 没有可验证的语音包时退化为当前对白语音，仍遵守静音与音量。
		clip = s.clip
	}
	if clip == "" {
		return
	}
	// 试听直接携带角色标签并标记 preview：Audio() 会按设置草稿的静音/角色音量
	// 计算增益、按草稿新旧语音解析文件，且不覆盖正篇对白重播目标 s.clip。
	if len(s.sounds) >= 32 {
		s.sounds = s.sounds[1:]
	}
	s.sounds = append(s.sounds, sound{kind: 2, name: clip, serial: nextClipSerial(), label: name, preview: true})
}

// voicePanelAction 供键盘/焦点确认（panelAction）触发语音设置项；指针点击在 dialog_ui.go 走相同状态字段。
func (s *Session) voicePanelAction(key string) {
	p := s.panel.options
	switch key {
	case "voice:roleNew":
		p.setRoleVoiceOld(max(0, min(s.panel.selected, len(s.voices.labels)-1)), false)
	case "voice:roleOld":
		p.setRoleVoiceOld(max(0, min(s.panel.selected, len(s.voices.labels)-1)), true)
	case "voice:allNew":
		p.setAllVoiceOld(false)
	case "voice:allOld":
		p.setAllVoiceOld(true)
	case "voice:preview":
		i := max(0, min(s.panel.selected, len(s.speakerNames())-1))
		old := i >= 0 && i < len(p.oldVoice) && p.oldVoice[i]
		s.previewRoleVoice(i, old)
	default:
		if strings.HasPrefix(key, "voice:role:") {
			if i, err := strconv.Atoi(key[len("voice:role:"):]); err == nil && i >= 0 && i < len(s.voices.labels) {
				s.panel.selected = i
			}
		}
	}
}
