package session

import (
	"strconv"

	"kizuna/enginego/core"
)

const loveTradeProgram = 20

// The original item table at 0x57b148 pairs ownership variables 57..64
// with prices. The route counts distinct items after the shop closes.
var loveTradeItems = [...]struct {
	name string
	price int32
}{
	{"秘薬鬼ごろし", 1}, {"魔性の母乳薬", 2}, {"魔蜂の二挿し", 3}, {"真実の香炉", 5},
	{"淫蟲の貼り型", 3}, {"命胎の秘薬", 2}, {"淫魔の粘液", 5}, {"淫獣の下着", 4},
}

func (s *Session) tradingItems() bool {
	return s.edition == lovePicker && s.routePicker.program == loveTradeProgram
}

func (s *Session) tradeItems() []vrmButton {
	v := s.machine.Variables()
	buttons := make([]vrmButton, 0, len(loveTradeItems)+1)
	for i, item := range loveTradeItems {
		id := strconv.Itoa(i+1)
		stem := "アイテム交換画面_"+id+"（"+item.name+"）"
		b := camoHot("pick-panel:"+strconv.Itoa(i), item.name, stem, "_target", "_click", v.Get(57+int32(i)) == 0)
		b.locked = stem+"_off.alp"
		buttons = append(buttons, b)
	}
	return append(buttons, vrmStates("pick:0", "退出", "共通_退出ボタン", "on", "target", "click", "", true))
}

func (s *Session) tradeButtons() []vrmButton {
	i := s.routePicker.character
	if i < 0 || i >= len(loveTradeItems) {
		return s.tradeItems()
	}
	if s.machine.Variables().Get(41) < loveTradeItems[i].price {
		return []vrmButton{camoHot("pick-close", "OK", "確認_魔素が足りていません", "target", "click", true)}
	}
	return []vrmButton{
		{key:"pick:1", label:"はい", base:"確認選択_はい.alp", target:"確認選択_はいカーソル.alp", click:"確認選択_はいクリック.alp", enabled:true},
		{key:"pick-close", label:"いいえ", base:"確認選択_いいえ.alp", target:"確認選択_いいえカーソル.alp", click:"確認選択_いいえクリック.alp", enabled:true},
	}
}

func (s *Session) tradeConfirm() {
	i := s.routePicker.character
	if i < 0 || i >= len(loveTradeItems) {
		return
	}
	v := s.machine.Variables()
	price := loveTradeItems[i].price
	index := 57+int32(i)
	// Revalidate on commit so repeated pointer-up events cannot charge
	// twice. All three values belong to the same native save snapshot.
	if v.Get(index) == 0 && v.Get(41) >= price {
		v.Set(41, v.Get(41)-price)
		v.Set(56, v.Get(56)+price)
		v.Set(index, 1)
	}
	s.routePicker.character = -1
	s.menuHover, s.vrmPressed = "", ""
	s.invalidate()
}

func (s *Session) exitTrade() (core.Step, error) {
	v := s.machine.Variables()
	return s.finishRoutePicker(v.Get(12), v.Get(13))
}

func (s *Session) drawMagicGauge() {
	s.vrmSprite("魔素ゲージ枠.alp")
	n := int(s.machine.Variables().Get(41))
	for i := 0; i < 5; i++ {
		if i < n {
			s.vrmAt("魔素on.alp", 938, 377-74*i)
		} else {
			s.vrmAt("魔素off.alp", 939, 398-74*i)
		}
	}
}

func (s *Session) drawTrade() {
	v := s.machine.Variables()
	if v.Get(30) == 1 {
		s.vrmSprite("アイテム交換画面_夕.bmp")
	} else {
		s.vrmSprite("アイテム交換画面.bmp")
	}
	s.drawMagicGauge()
	if i := s.routePicker.character; i >= 0 && i < len(loveTradeItems) {
		for _, b := range s.tradeItems() {
			s.drawVRMButton(b)
		}
		if v.Get(41) < loveTradeItems[i].price {
			s.vrmSprite("確認_魔素が足りていません.alp")
		} else {
			s.vrmSprite("確認枠.alp")
			s.vrmSprite("確認_このアイテムを交換しますか？.alp")
		}
	}
}
