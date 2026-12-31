package classic

import (
	"strings"

	"kizuna/enginego/brand/kaguya/format"
)

// 初代的 ceca003 由 ceca000 和 cec0003 组成。即使完整名称在
// SP_ 中存在，也可能仅是全屏透明的表情层，不能省略身体。
func firstPortrait(name string) (string, string) {
	if len(name) < 7 || name[4:7] == "000" {
		return "", ""
	}
	return name[:4]+"000"+name[7:], name[:3]+"0"+name[4:]
}

// STD01 的两条引用使用编辑器扩展名 .prs，运行时都在 SP_ 中。
// 保留 AO 图片各自的画布坐标，避免把裁过边的表情单独居中。
func sequelPortrait(b []byte) (string, string) {
	if len(b) < 7 || string(b[:6]) != "\x05STD01" {
		return "", ""
	}
	read := func(pos int) (string, int) {
		if pos >= len(b) { return "", len(b) }
		end := pos + 1 + int(b[pos])
		if end > len(b) { return "", len(b) }
		key := strings.ToLower(string(b[pos+1:end]))
		if !strings.HasSuffix(key, ".prs") { return "", len(b) }
		return key[:len(key)-4], end+8
	}
	body, off := read(6)
	face, _ := read(off)
	return body, face
}

func (s *Session) dungeonPortrait(name string) (string, string) {
	var body, face string
	if s.rpgNative.dc2 {
		if stand := s.arcs["stand"]; stand != nil {
			if b, err := stand.Read(name+".stand"); err == nil {
				body, face = sequelPortrait(b)
			}
		}
	} else {
		body, face = firstPortrait(name)
	}
	sp := s.arcs["sp_"]
	if sp == nil || body == "" || face == "" || !sp.Has(body+".sp_") || !sp.Has(face+".sp_") {
		return "", ""
	}
	return body, face
}

// 剧情读档从消息指令开始，前面的图层指令不会再次执行。
// 仅保存资源名，复用 DAT 伴随文件的校验，不持久化解码像素。
type dungeonStage struct {
	Names [5]string
	Color uint32
}

func (s *Session) restoreDungeonStage(c *walkCheckpoint) {
	var stage *dungeonStage
	if c != nil { stage = c.Stage }
	if stage == nil { stage = s.legacyDungeonStage() }
	if stage == nil { return }
	s.clearADVScene(stage.Color)
	for i, name := range stage.Names {
		if name == "" { continue }
		slot := i
		if i == 1 { slot = 7 }
		// 恢复场景不能把旧档中的画面登记为新解锁的 CG。
		viewed := s.viewed
		s.viewed = nil
		s.setADVLayer(slot, name)
		s.viewed = viewed
	}
}

// 早期移植版只保存了消息位置。只重建当前脚本中连续的舞台指令，
// 不执行变量、战斗、音频和选项，也不猜测跨分支的历史选择。
func (s *Session) legacyDungeonStage() *dungeonStage {
	if s.pc < 12 || s.pc > len(s.code) || s.rpgNative == nil { return nil }
	var preview Session
	for pc := 12; pc < s.pc; {
		b := s.code[pc:s.pc]
		if len(b)<4 { return nil }
		op, l, x, y := int(b[0]), int(b[1]), int(b[2]), int(b[3])
		if l<4 || l>len(b) { return nil }
		n := s.extra(op,l,x,y,b[4:l])
		if n<0 || n>len(b)-l { return nil }
		switch op {
		case 2,3,4,5,6,7,8,0x0c:
			preview.clearADVScene(0)
		case 0x15:
			if l==8 && y!=8 { preview.setADVLayer(y,format.GameSysString(b[l:l+n])) }
		case 0x16:
			switch x {
			case 0x1a,0x1c,0x1e: preview.clearADVScene(0xff000000)
			case 0x20: preview.clearADVScene(0xffffffff)
			}
		case 0x17:
			preview.setADVLayer(x,"")
		}
		pc += l+n
	}
	stage := &dungeonStage{Color:preview.stageColor}
	for j := range stage.Names { stage.Names[j]=preview.layers[j].name }
	return stage
}
