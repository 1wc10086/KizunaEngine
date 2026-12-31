package vm

import "strings"

func advButtonName(btn *Button) string {
	name:=strings.ToUpper(btn.Asset)
	return strings.TrimSuffix(name,".PGD")
}

func (m *Machine) advVoiceButton() *Button {
	group:=m.Text.ButtonGroup
	if state:=m.lookupButtonGroup(group);state!=nil && state.AdvVoice>=0 {
		if btn:=m.Buttons.Get(group,state.AdvVoice);btn!=nil {
			return btn
		}
	}
	for _,btn:=range m.Buttons.buttons {
		if btn.Group==group && advButtonName(btn)=="MAIN_BTN_VOICE" {
			return btn
		}
	}
	return nil
}

func (m *Machine) syncADVVoiceButton() {
	if btn:=m.advVoiceButton();btn!=nil {
		hasVoice:=m.Text.Voice!=0 && m.Text.Voice!=0x0fffffff
		btn.Enabled=hasVoice
		btn.Toggle=3
		if hasVoice {
			btn.Toggle=0
		}
	}
}

// Keep script-visible button state intact while deriving the visibility and
// alpha of the native ADV toolbar. In particular, the voice plate can carry a
// speaker name even for a line without audio.
func (m *Machine) ADVButtonPresentation(btn *Button)(visible bool,alpha uint8) {
	if btn==nil || !btn.Visible {
		return false,0
	}
	alpha=btn.Alpha
	name:=advButtonName(btn)
	isVoice:=name=="MAIN_BTN_VOICE"
	if !isVoice && !(btn.Group==0 && strings.HasPrefix(name,"MAIN_BTN_")) {
		return true,alpha
	}
	if !m.Text.Initialized || !m.Text.Visible || m.Text.Body=="" || m.History.active {
		return false,0
	}
	if isVoice {
		return m.Text.HasName || btn.Enabled,alpha
	}
	if !btn.Enabled {
		return false,0
	}
	if alpha==0 && (name=="MAIN_BTN_QSAVE" || name=="MAIN_BTN_QLOAD") {
		for _,peer:=range m.Buttons.buttons {
			if peer.Group!=0 || !peer.Visible || !peer.Enabled {continue}
			peerName:=advButtonName(peer)
			if peerName!="MAIN_BTN_QSAVE" && peerName!="MAIN_BTN_QLOAD" {
				alpha=max(alpha,peer.Alpha)
			}
		}
		return alpha!=0,alpha
	}
	return true,alpha
}

func (m *Machine) advNameVisual(line TextLine) TextLine {
	lane := m.advActionLane(true)
	line = applyADVAction(line, lane)
	line.HasDepth,line.Depth=true,m.ADVDepth()+1
	if plate:=m.advVoiceButton();plate!=nil && plate.Visible {
		geometry:=buttonGeometry(plate)
		m.ApplyButtonVisual(plate,&geometry)
		cellHeight:=plate.Height*geometry.ScaleY/100
		line.Y=geometry.Y+(cellHeight-line.Size)/2+int32(lane.Position[1]+lane.Shake[1])
		line.Depth=plate.Priority-geometry.Z+1
	}
	return line
}
