// CVNS 窗口使用独立消息模型，接入共同的输入、字体字形和资源宿主。
package session

import (
	"fmt"

	"kizuna/enginego/brand/cmvs/vm"
	"kizuna/enginego/brand/cmvs/format"
)

func cvnsMessageCommand(command uint16) bool {
	entry := vm.CvnsEntry(command)
	if entry == nil {
		return false
	}
	switch entry.Capability {
	case vm.CapWindows, vm.CapWindowImages, vm.CapWindowButtons, vm.CapMessageWait:
		return command >= 0x400
	}
	return false
}

func (s *Session) cmvsCvnsMessage(c *callCtx) (bool,error) {
	face := s.fontFaceName
	if len(face) == 0 {
		face = []byte("MS Gothic")
	}
	settings := fontCellSettings{Speed: s.textSpeed, Outline: s.textOutlineDefault}
	h := &s.cvnsMessages
	switch c.cmd {
	case 0x512, 0x520, 0x610, 0x611:
		read, _ := s.state.Bit(0)
		voice := false
		for _, playing := range s.voicePlaying {
			voice = voice || playing
		}
		ctx := cvnsMsgWaitContext{
			Skip: s.flags.skip || s.heldAct[actionSkipKey], ReadEligible: read, ReadSkip: s.readSkipOn,
			Bypass: s.flags.bypass, AutoAdvance: s.flags.auto, SyncVoice: s.autoSyncVoice,
			GestureResult: s.releasedAct[actionLeft] || s.releasedAct[actionEnter],
			DeltaMS: s.deltaMS, VoicePlaying: voice, VoiceWaitMS: s.autoVoiceWaitU,
			TextDelayMS: uint32(max(s.autoBase, 0)), PointerX: s.pointerX, PointerY: s.pointerY,
		}
		stop, err := h.cvnsMsgHandleWait(c, &s.cvnsTexts, settings, face, ctx)
		if err == nil && ctx.GestureResult {
			s.releasedAct[actionLeft], s.releasedAct[actionEnter] = false, false
		}
		return stop,err
	case 0x530:
		return h.cvnsMsgHandleImage(c,s.loadImage)
	case 0x553,0x631:
		return h.cvnsMsgHandlePointer(c,s.pointerX,s.pointerY,s.pressedAct[actionLeft],func(){
			s.pressedAct[actionLeft] = false
		})
	case 0x600:
		a,err:=c.args(2)
		if err!=nil{return false,err}
		name,err:=c.m.ResolveString(a[0])
		if err!=nil{return false,err}
		data,found,err:=s.readImageBytes(name)
		if err!=nil{return false,err}
		if !found{return false,fmt.Errorf("cmvs: external glyph sheet %q is missing",decodeText(name))}
		mask,err:=format.DecodeMask(data)
		if err!=nil{return false,err}
		if _,err=c.finish(2);err!=nil{return false,err}
		h.ExternalGlyphs.addSheet(a[1],uint32(mask.W),uint32(mask.H),mask.Alpha)
		return false,nil
	case 0x601:
		a,err:=c.args(2)
		if err!=nil{return false,err}
		if _,err=c.finish(2);err!=nil{return false,err}
		h.ExternalGlyphs.extractGlyph(a[0],uint16(a[1]))
		return false,nil
	}
	return h.cvnsMsgHandle(c,&s.cvnsTexts,settings,face,[2]int32{int32(s.screenW),int32(s.screenH)})
}
