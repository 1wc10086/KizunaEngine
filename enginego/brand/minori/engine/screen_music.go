package engine

import (
	"fmt"
	"sort"
	"strings"
	"kizuna/enginego/brand/minori/gfx"
	"time"

	"kizuna/enginego/brand/minori/gallery"
	"kizuna/enginego/brand/minori/ui"
	"kizuna/enginego/core"
)

// musicDoubleClick 是我们自己判断双击的窗口。原版双击计数来自宿主输入，
// 这里没有 ClickCount，只能用上一次点中的行与时间近似。
const musicDoubleClick = 400 * time.Millisecond

// OpenMusicScreen 打开音乐鉴赏，并把当前界面记到 Phase.Prev。
func (r *Runtime) OpenMusicScreen() {
	if r.Phase.Kind == PhaseMusicMenu {
		return
	}
	hd := r.uiFamily() == ui.UiFamilyHd
	var m *gallery.MusicMenu
	if r.Vfs == nil || r.Profile.EdenUI {
		m=gallery.OpenMusicMenu()
		m.HD=hd
	} else {
		var tracks []string
		for _,name:=range r.Vfs.EntryNames("bgm") {
			low:=strings.ToLower(name)
			if (strings.HasSuffix(low,".ogg") || strings.HasSuffix(low,".wav")) && !strings.Contains(low,"_radio") { tracks=append(tracks,name) }
		}
		sort.Strings(tracks)
		m=gallery.OpenDynamicMusicMenu(tracks,hd)
		m.Subdir=r.image("memories/music/base.png")!=nil && r.image("memories/music/tracknumber.png")!=nil
		if m.Subdir {
			count:=countMusicCells(r.image("memories/music/tracknumber.png"))
			m.Cells=&count
		}
	}
	r.screenStopAllAudio()
	prev := r.Phase
	r.Phase = Phase{Kind: PhaseMusicMenu, Music: m, Prev: &prev}
	r.step = core.StepAwaitTitle
}

// compactMusicTracks 去掉静态表里的空槽位，供子目录格子使用。
func compactMusicTracks() []string {
	out := make([]string, 0, len(gallery.MusicTracks))
	for _, name := range gallery.MusicTracks {
		if name != "" {
			out = append(out, name)
		}
	}
	return out
}

// ComposeMusicScreen 画底图、曲目列表/格子、当前播放高亮和按钮提示。
func (r *Runtime) ComposeMusicScreen() {
	m := r.Phase.Music
	if m == nil || !r.beginScreenFrame() {
		return
	}
	if m.Subdir {
		r.composeNativeMusic(m)
	} else if r.screenDrawBase(m.Base()) {
		if h:=m.Highlight; h>=0 && h<16 {
			x,y:=float32(99),float32(40)
			if m.HD { x,y=134,102 }
			r.drawImage("musicNote.png",[4]float32{x,y+32*float32(h),10,15},m.Alpha(),gfx.BlendNormal)
		}
		if m.Playing && !m.HD {
			r.musicDigits("musicLargeFont.png",32,48,m.Elapsed/60,gallery.MusicTimeMinAt,m.Alpha())
			r.musicDigits("musicLargeFont.png",32,48,m.Elapsed%60,gallery.MusicTimeSecAt,m.Alpha())
			r.musicDigits("musicSmallFont.png",16,16,uint32(max(m.PlayingAbs,0)%gallery.MusicModeTracks+1),gallery.MusicTrackNoAt,m.Alpha())
		}
	} else {
		r.screenAddText("MUSIC",24,44,28,screenTextColor)
		r.composeMusicRows(m)
		r.composeMusicControls(m)
	}
	r.finishScreenFrame()
}

func (r *Runtime) composeNativeMusic(m *gallery.MusicMenu) {
	a:=m.Alpha()
	full:=[4]float32{0,0,r.screenW(),r.screenH()}
	for _,name:=range []string{"memories/music/base.png","memories/music/tracknumber.png"} { r.drawImage(name,full,a,gfx.BlendNormal) }
	x,y:=float32(r.cursorX),float32(r.cursorY)
	for i:=0;i<m.SubdirCount();i++ {
		rect:=gallery.MusicSubdirCellRect(i)
		if int(m.PlayingAbs)==i || gallery.InRect(x,y,rect) { r.drawSheetPart("memories/music/tracknumberOver.png",[4]float32(rect),a) }
	}
	for _,rect:=range []gallery.Rect{gallery.MusicSubdirBtnPlay,gallery.MusicSubdirBtnStop,gallery.MusicSubdirBtnPrev,gallery.MusicSubdirBtnNext,gallery.MusicSubdirBtnExit} {
		if gallery.InRect(x,y,rect) || (rect==gallery.MusicSubdirBtnPlay && m.Playing) { r.drawSheetPart("memories/music/baseOver.png",[4]float32(rect),a) }
	}
	r.drawImage("memories/music/knob.png",[4]float32{gallery.MusicSubdirKnobX(m.Volume),gallery.MusicSubdirVolume[1],gallery.MusicSubdirKnob,gallery.MusicSubdirKnob},a,gfx.BlendNormal)
	shown:=m.PlayingAbs
	if shown<0 { shown=m.Selected }
	if name,ok:=m.TrackAt(int(shown));ok {
		name=strings.ReplaceAll(name,"\\","/")
		if i:=strings.LastIndex(name,"/");i>=0 { name=name[i+1:] }
		if i:=strings.LastIndex(name,".");i>=0 { name=name[:i] }
		r.screenAddText(fmt.Sprintf("%03d  %s",shown+1,name),gallery.MusicSubdirTitle[0]+36,gallery.MusicSubdirTitle[1]+26,18, configScreenColor(screenTextColor,a))
	}
}

// composeMusicRows 画通用列表的 16 行曲目。
func (r *Runtime) composeMusicRows(m *gallery.MusicMenu) {
	trackHit := gallery.MusicTrackHit
	if m.HD {
		trackHit = gallery.MusicTrackHitHD
	}
	for row := 0; row < gallery.MusicModeTracks; row++ {
		abs := m.Mode*gallery.MusicModeTracks + row
		track, ok := m.TrackAt(abs)
		if !ok {
			continue
		}
		y := trackHit[1] + float32(row)*gallery.MusicRowH
		rowRect := gallery.Rect{trackHit[0], y, trackHit[2], y + gallery.MusicRowH}
		color := screenDimColor
		switch {
		case int(m.PlayingAbs) == abs, int(m.Highlight) == row:
			r.screenShadeRect(rowRect, [4]uint8{255, 210, 74, 40})
			color = screenAccentColor
		case int(m.Selected) == row:
			r.screenShadeRect(rowRect, [4]uint8{255, 255, 255, 28})
			color = screenTextColor
		}
		r.screenAddText(fmt.Sprintf("%02d  %s", abs+1, track), rowRect[0]+8, y+22, 22, color)
	}
	if h := int(m.Highlight); h >= 0 && h < gallery.MusicModeTracks {
		noteY := trackHit[1] + 6 + 32*float32(h)
		note := gallery.Rect{99, noteY, 109, noteY + 15}
		if !r.screenDrawThumb("musicNote.png", note) {
			r.screenShadeRect(note, [4]uint8{255, 210, 74, 200})
		}
	}
}

// composeMusicCells 画子目录版面的曲目格。
func (r *Runtime) composeMusicCells(m *gallery.MusicMenu) {
	for i := 0; i < m.SubdirCount(); i++ {
		rect := gallery.MusicSubdirCellRect(i)
		track, ok := m.TrackAt(i)
		if rect == (gallery.Rect{}) || !ok {
			continue
		}
		color := screenDimColor
		if int(m.PlayingAbs) == i || int(m.Selected) == i {
			r.screenShadeRect(rect, [4]uint8{255, 210, 74, 40})
			color = screenAccentColor
		}
		r.screenAddText(fmt.Sprintf("%02d %s", i+1, truncateRunes(track, 8)), rect[0]+4, rect[1]+20, 14, color)
	}
}

// composeMusicControls 画页码、播放状态和按钮提示。
func (r *Runtime) composeMusicControls(m *gallery.MusicMenu) {
	pages := max(m.PageCount(), 1)
	r.screenAddText(fmt.Sprintf("PAGE %d / %d", m.Mode+1, pages), r.screenW()-160, 30, 20, screenDimColor)
	if m.Playing {
		if track, ok := m.CurrentPlaying(); ok {
			r.screenAddText("PLAYING  "+truncateRunes(track, 32), 24, r.screenH()-16, 20, screenAccentColor)
		}
	}
	if m.Subdir {
		r.screenAddCenteredText("PLAY", gallery.MusicSubdirBtnPlay, 16, screenTextColor)
		r.screenAddCenteredText("STOP", gallery.MusicSubdirBtnStop, 16, screenTextColor)
		r.screenAddCenteredText("PREV", gallery.MusicSubdirBtnPrev, 16, screenTextColor)
		r.screenAddCenteredText("NEXT", gallery.MusicSubdirBtnNext, 16, screenTextColor)
		r.screenAddCenteredText("EXIT", gallery.MusicSubdirBtnExit, 16, screenTextColor)
		return
	}
	if m.HD {
		// HD 版面没有 MODE/上一页，按钮坐标也整体下移。
		r.screenAddCenteredText("PREV", gallery.MusicBtnPrevHD, 14, screenTextColor)
		r.screenAddCenteredText("PLAY", gallery.MusicBtnPlayHD, 14, screenTextColor)
		r.screenAddCenteredText("STOP", gallery.MusicBtnStopHD, 14, screenTextColor)
		r.screenAddCenteredText("NEXT", gallery.MusicBtnNextHD, 14, screenTextColor)
		r.screenAddCenteredText("PAGE >", gallery.MusicBtnNextPageHD, 18, screenTextColor)
		r.screenAddCenteredText("EXIT", gallery.MusicBtnExitHD, 18, screenTextColor)
		return
	}
	r.screenAddCenteredText("PREV", gallery.MusicBtnPrev, 14, screenTextColor)
	r.screenAddCenteredText("PLAY", gallery.MusicBtnPlay, 14, screenTextColor)
	r.screenAddCenteredText("STOP", gallery.MusicBtnStop, 14, screenTextColor)
	r.screenAddCenteredText("NEXT", gallery.MusicBtnNext, 14, screenTextColor)
	r.screenAddCenteredText("MODE", gallery.MusicBtnMode, 18, screenTextColor)
	r.screenAddCenteredText("< PAGE", gallery.MusicBtnPrevPage, 18, screenTextColor)
	r.screenAddCenteredText("PAGE >", gallery.MusicBtnNextPage, 18, screenTextColor)
	r.screenAddCenteredText("EXIT", gallery.MusicBtnExit, 18, screenTextColor)
}

// MusicScreenPointer 处理音乐鉴赏的指针输入，返回 true 表示已消费。
func (r *Runtime) MusicScreenPointer(op uint32, x, y int32) bool {
	m := r.Phase.Music
	if m == nil {
		return false
	}
	px, py := float32(x), float32(y)
	switch op {
	case 0, 6: // 移动/拖动：只用于音量滑杆
		if m.VolumeDrag {
			m.DragVolume(px)
			r.musicVolumeChanged(m.Volume)
			return true
		}
		return false
	case 2: // 松开
		if m.VolumeDrag {
			m.VolumeDrag = false
			return true
		}
		return true
	case 4, 5, 7: // 右键/取消
		m.Close()
		return true
	case 1, 3:
	default:
		return false
	}
	// 淡入未完成时原版不响应点击。
	if m.Fade < 255 {
		return true
	}
	hit := m.HitTest(px, py)
	switch hit.Kind {
	case gallery.MusicHitRow:
		count := int32(1)
		now := time.Now()
		if m.LastClick != nil && m.LastClick.Row == int32(hit.Index) && now.Sub(m.LastClick.At) < musicDoubleClick {
			count = 2
		}
		m.LastClick = &gallery.MusicClick{Row: int32(hit.Index), At: now}
		if track, ok := m.ClickRow(int32(hit.Index), count); ok {
			r.playMenuTrack(track)
		}
	case gallery.MusicHitCell:
		if track, ok := m.PlayAbs(hit.Index); ok {
			r.playMenuTrack(track)
		}
	case gallery.MusicHitPlay:
		if m.Selected >= 0 {
			var track string
			var ok bool
			if m.Subdir { track,ok=m.PlayAbs(int(m.Selected)) } else { track,ok=m.Play(m.Selected) }
			if ok { r.playMenuTrack(track) }
		}
	case gallery.MusicHitStop:
		m.Stop()
		r.stopMenuTrack()
	case gallery.MusicHitPrev, gallery.MusicHitNext:
		dir := int32(-1)
		if hit.Kind == gallery.MusicHitNext {
			dir = 1
		}
		if m.Subdir {
			if track, ok := m.StepAbs(dir); ok {
				r.playMenuTrack(track)
			}
		} else if track, ok := m.Step(dir); ok {
			r.playMenuTrack(track)
		}
	case gallery.MusicHitMode:
		if m.ToggleMode() {
			r.stopMenuTrack()
		}
	case gallery.MusicHitPrevPage:
		if m.TurnMode(-1) {
			r.stopMenuTrack()
		}
	case gallery.MusicHitNextPage:
		if m.TurnMode(1) {
			r.stopMenuTrack()
		}
	case gallery.MusicHitExit:
		m.Close()
	case gallery.MusicHitVolume:
		m.StartVolumeDrag(px)
		r.musicVolumeChanged(m.Volume)
	}
	return true
}

// playMenuTrack 把试听曲目物化成 BGM 事件。原版鉴赏只播一遍，所以 Loop=false。
func (r *Runtime) playMenuTrack(track string) {
	if track == "" {
		return
	}
	path, ok := r.audioPath(AudioCommand{Kind: AudioBGM, Name: track})
	if !ok {
		return
	}
	volume := float64(1)
	if r.Settings != nil {
		volume = float64(r.Settings.VolumeBGM) / 100
		if r.Phase.Music!=nil && r.Phase.Music.Subdir { volume=float64(r.Phase.Music.Volume)/100 }
		if r.Settings.MuteBGM {
			volume = 0
		}
	}
	r.musicSerial=r.nextAudioSerial()
	r.musicPath=path
	r.musicTicks=0
	r.audioPending = append(r.audioPending, core.AudioEvent{
		Kind: 0, Path: path, Volume: volume, Loop: false, Channel: musicChannel, Group: musicChannel, Serial:r.musicSerial,
	})
}

// stopMenuTrack 发出 BGM 停止事件（Kind 3）。
func (r *Runtime) stopMenuTrack() {
	r.musicPath=""
	r.audioPending = append(r.audioPending, core.AudioEvent{Kind: 3, Channel: musicChannel, Group: musicChannel})
}

// MusicScreenTick 推进淡入淡出；关闭完成后回 Prev 并停止试听。
func (r *Runtime) MusicScreenTick() {
	m := r.Phase.Music
	if m == nil {
		return
	}
	m.Tick()
	if m.Playing { r.musicTicks++;m.Elapsed=uint32(r.musicTicks/TicksPerSecond) }
	if m.Dead {
		if m.Playing || m.PlayingAbs >= 0 {
			r.stopMenuTrack()
		}
		r.screenRestorePrev()
	}
}


func (r *Runtime) musicVolumeChanged(value int64) {
	r.audioPending=append(r.audioPending,core.AudioEvent{Kind:7,Channel:musicChannel,Group:musicChannel,Volume:float64(value)/100})
}


func countMusicCells(img *gfx.Image) int {
	if img==nil || !img.Valid() || img.LogicalW<=0 || img.LogicalH<=0 { return 0 }
	sx,sy:=float32(img.W)/img.LogicalW,float32(img.H)/img.LogicalH
	for i:=0;i<gallery.MusicSubdirMaxCells;i++ {
		rect:=gallery.MusicSubdirCellRect(i)
		marked:=false
		for y:=int(rect[1]*sy);y<min(img.H,int(rect[3]*sy)) && !marked;y++ {
			for x:=int(rect[0]*sx);x<min(img.W,int(rect[2]*sx));x++ {
				if img.RGBA[(y*img.W+x)*4+3]>0 { marked=true;break }
			}
		}
		if !marked { return i }
	}
	return gallery.MusicSubdirMaxCells
}

func (r *Runtime) musicDigits(name string,w,h float32,value uint32,pos [2]float32,a float32) {
	for i,digit:=range [2]uint32{value/10%10,value%10} {
		r.drawImageUV(name,[4]float32{pos[0]+float32(i)*w,pos[1],w,h},[4]float32{float32(digit)/11,0,1.0/11,1},a,gfx.BlendNormal)
	}
}
