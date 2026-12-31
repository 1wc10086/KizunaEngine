package classic

// ADV 的属性页由几个不同的对话框拼成。同一 ID 在相邻页可能是音量、
// 角色名或读速，布局用原模板 ID 与控件 ID 两者定位，磁盘偏移由版本决定。
type effectOptions struct {
	blockEffectSkip, blockMovie bool
	fade, wipe, loopSE, waitVoice, repeatVoice, continueMap, continueGame bool
	confirmQuickSave, confirmQuickLoad, skipThumbnail                     bool
	stopEffects, smooth, loopVoice, autoSave, specialHidden, showChoice    bool
	dateTime                                                              bool
	effectRate, freeScrollRate                                            int
}
type effectOffsets struct {
	fade, wipe, loopSE, waitVoice, repeatVoice, continueMap, continueGame int
	dateTime                                                              int
}

func (s *Session) effectOffsets() effectOffsets {
	switch s.layout.size {
	case 0x474, 0x488:
		return effectOffsets{fade: 28, wipe: 24}
	}
	if s.book == nil {
		return effectOffsets{}
	}
	switch s.book.cg {
	case 0x42da48:
		return effectOffsets{fade: 32, wipe: 28, waitVoice: 40, dateTime: 56}
	case 0x46c0a0:
		return effectOffsets{fade: 36, wipe: 32, waitVoice: 44, repeatVoice: 68}
	case 0x49c158, 0x4a8790:
		return effectOffsets{40, 36, 28, 60, 84, 48, 56, 0}
	case 0x4a9618:
		return effectOffsets{fade: 40, wipe: 36, loopSE: 28, waitVoice: 60, repeatVoice: 84}
	case 0x4a43b8:
		return effectOffsets{44, 40, 32, 68, 92, 52, 0, 0}
	case 0x49aa80:
		return effectOffsets{48, 44, 36, 72, 96, 56, 0, 0}
	}
	return effectOffsets{}
}

// 读取和写回共用映射。即使在用户打开属性页之后其它操作写入了快存
// 游标、解锁记录或未知高位，也只替换本次确实改过的字段。
func (s *Session) effectFields(b []byte, draft *effectOptions) {
	cur := &s.effectOptions
	field := func(off int, old *bool, next bool, inverse bool) {
		if off <= 0 || off > len(b)-4 {
			return
		}
		if draft == cur {
			*old = (num(b[off:]) != 0) != inverse
		} else if *old != next {
			v := uint32(0)
			if next != inverse {
				v = 1
			}
			le.PutUint32(b[off:], v)
		}
	}
	l := s.effectOffsets()
	field(l.fade, &cur.fade, draft.fade, false)
	field(l.wipe, &cur.wipe, draft.wipe, false)
	field(l.loopSE, &cur.loopSE, draft.loopSE, false)
	field(l.waitVoice, &cur.waitVoice, draft.waitVoice, false)
	field(l.repeatVoice, &cur.repeatVoice, draft.repeatVoice, false)
	field(l.continueMap, &cur.continueMap, draft.continueMap, false)
	field(l.continueGame, &cur.continueGame, draft.continueGame, false)
	field(l.dateTime, &cur.dateTime, draft.dateTime, false)
	if x := s.linkDisplayOffset(); x != 0 && x <= len(b)-28 {
		fx := s.animationOffset() + 4
		field(x+4, &cur.smooth, draft.smooth, false)
		field(fx, &cur.stopEffects, draft.stopEffects, true)
		if draft == cur {
			cur.effectRate = min(3, max(0, num(b[fx+4:])))
		} else if draft.effectRate != cur.effectRate {
			le.PutUint32(b[fx+4:], uint32(draft.effectRate))
		}
		if s.length == 829 && x+24 <= len(b) {
			field(x+20, &cur.specialHidden, draft.specialHidden, false)
		}
		if s.length == 1108 && len(b) == 1108 {
			field(x+36, &cur.skipThumbnail, draft.skipThumbnail, true)
			field(x+44, &cur.confirmQuickSave, draft.confirmQuickSave, false)
			field(x+48, &cur.confirmQuickLoad, draft.confirmQuickLoad, false)
			field(x+52, &cur.autoSave, draft.autoSave, false)
			if draft == cur {
				cur.freeScrollRate = min(3, max(0, num(b[x+28:])))
			} else if draft.freeScrollRate != cur.freeScrollRate {
				le.PutUint32(b[x+28:], uint32(min(3, max(0, draft.freeScrollRate))))
			}
		}
	}
}

func (p *effectOptions) setting(key string) *bool {
	switch key {
	case "effectSkip":
		return &p.blockEffectSkip
	case "fade":
		return &p.fade
	case "wipe":
		return &p.wipe
	case "loopSE":
		return &p.loopSE
	case "waitVoice":
		return &p.waitVoice
	case "repeatVoice":
		return &p.repeatVoice
	case "blockMovie":
		return &p.blockMovie
	case "mapSkip":
		return &p.continueMap
	case "gameSkip":
		return &p.continueGame
	case "confirmQuickSave":
		return &p.confirmQuickSave
	case "confirmQuickLoad":
		return &p.confirmQuickLoad
	case "thumbnail":
		return &p.skipThumbnail
	case "stopEffects":
		return &p.stopEffects
	case "smooth":
		return &p.smooth
	case "loopVoice":
		return &p.loopVoice
	case "autoSave":
		return &p.autoSave
	case "dateTime":
		return &p.dateTime
	case "specialHidden":
		return &p.specialHidden
	case "showChoice":
		return &p.showChoice
	}
	return nil
}
func (s *Session) effectKey(page, id int) string {
	if key := s.wflEffectKey(page, id); key != "" { return key }
	l := s.effectOffsets()
	switch page {
	case 102:
		switch {
		case id == 1003 && l.fade == 28 || id == 1003 && l.fade == 32 || id == 1005 && l.fade >= 36:
			return "fade"
		case id == 1005 && (l.wipe == 24 || l.wipe == 28) || id == 1006 && l.wipe >= 32:
			return "wipe"
		case id == 32771 && l.loopSE != 0:
			return "loopSE"
		case id == 1007 && l.waitVoice == 40:
			return "waitVoice"
		case id == 1019 && l.dateTime != 0:
			return "dateTime"
		}
	case 103:
		switch {
		case id == 1008 && l.waitVoice != 0:
			return "waitVoice"
		case id == 1001 && l.repeatVoice != 0:
			return "repeatVoice"
		case (id == 32772 || id == 1002) && l.continueMap != 0:
			return "mapSkip"
		case id == 32773 && l.continueGame != 0:
			return "gameSkip"
		}
	case 210:
		if s.length == 1108 && id == 1020 {
			return "loopVoice"
		}
	case 104:
		if id == 1023 && s.linkDisplayOffset() != 0 {
			return "smooth"
		}
	case 211, 217, 180:
		if id == 1032 && s.linkDisplayOffset() != 0 {
			return "stopEffects"
		}
		if page == 211 && s.length == 1108 && id == 1029 {
			return "showChoice"
		}
		if page == 180 && s.length == 829 && id == 1033 {
			return "specialHidden"
		}
	case 212:
		if id == 1023 && s.linkDisplayOffset() != 0 {
			return "smooth"
		}
	case 216:
		if s.length == 1108 {
			switch id {
			case 1025:
				return "thumbnail"
			case 1020:
				return "confirmQuickSave"
			case 1026:
				return "confirmQuickLoad"
			case 1022:
				return "autoSave"
			}
		}
	}
	return ""
}

func (s *Session) stopSkipHere() bool {
	if (len(s.routes) > 0 || s.world != nil && s.world.wardrobe == nil && !s.world.contract) && (s.effectOffsets().continueMap != 0 || s.roomEdition() != "") {
		return !s.continueMap
	}
	return s.stopAtChoice
}
