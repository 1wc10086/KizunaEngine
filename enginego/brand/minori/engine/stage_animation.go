package engine

import (
	"strconv"
	"strings"

	"kizuna/enginego/brand/minori/format"
	"kizuna/enginego/brand/minori/gfx"
	"kizuna/enginego/brand/minori/imagefx"
	"kizuna/enginego/brand/minori/stage"
)

type stageAnimation struct {
	clip *format.Sqz
	ticks uint64
	face *stage.CgAnim
	ani *format.Ani
	faceLoaded bool
}

// Keep both sides of a transition alive so switching a pose does not restart
// the SQZ background or discard an animation that is still being blended.
func (r *Runtime) tickStageAnimations() {
	if r.voicePlaying {
		r.voiceTicks++
		_,_ = r.voiceSample()
	}
	if r.Scene != r.animationScene {
		r.stageAnimations = nil
		r.animationScene = r.Scene
	}
	if r.Scene == nil || r.Vfs == nil || r.Settings == nil || r.Settings.Animation == 0 {
		r.stageAnimations = nil
		return
	}
	if r.stageAnimations == nil {
		r.stageAnimations = make(map[string]*stageAnimation)
	}
	scene := r.Scene
	current := scene.StageSnapshot()
	names := make(map[string]bool)
	if current.Bg != nil {
		names[current.Bg.Name] = true
	}
	for _,name := range current.FgLayers {
		names[name] = true
	}
	if current.FgPrefix != "" {
		names[current.FgPrefix] = true
	}
	for _,stand := range current.Stands {
		if stand.Visible && stand.Movie == nil && stand.Resource != "" {
			names[stand.Resource] = true
		}
	}
	for name,animation := range r.stageAnimations {
		if !names[name] && !scene.ClipInTransition(name) {
			delete(r.stageAnimations,name)
		} else {
			animation.ticks++
		}
	}
	for name := range names {
		if _,ok := r.stageAnimations[name]; !ok {
			r.stageAnimations[name] = &stageAnimation{clip:r.Vfs.Sqz(imagefx.BaseName(name))}
		}
	}
	if scene.ActiveTr != nil {
		return
	}
	seq:=2
	if r.VM != nil {
		if value,err:=strconv.Atoi(r.VM.Globals()["EYE_SEQ_DEFAULT"]);err==nil {
			seq=value
		}
	}
	for name:=range names {
		animation:=r.stageAnimations[name]
		if animation.faceLoaded {
			continue
		}
		animation.faceLoaded=true
		base:=imagefx.BaseName(name)
		animation.ani=r.Vfs.Ani(base)
		animation.face=stage.CgAnimFromAni(base,animation.ani,seq)
	}
	var speaker, voice string
	if msg:=scene.Message;msg!=nil {
		if msg.Speaker!=nil { speaker=stage.NormalizeSpeakerName(*msg.Speaker) }
		if msg.Voice!=nil { voice=*msg.Voice }
	}
	exact:=false
	var voiceMatch *stage.CgAnim
	var candidates int
	var mouths int
	var singleActor string
	for name:=range names {
		anim:=r.stageAnimations[name].face
		if anim==nil { continue }
		if voice!="" && anim.MatchesVoice(voice) {
			voiceMatch=anim
			candidates++
		}
		for i:=range anim.Chars {
			actor:=&anim.Chars[i]
			exact=exact || actor.MatchesSpeaker(speaker)
			if actor.HasMouth() {
				mouths++
				base:=strings.ReplaceAll(anim.PNG,"\\","/")
				if i:=strings.LastIndex(base,"/");i>=0 { base=base[i+1:] }
				if !strings.HasPrefix(base,"st_") { singleActor=actor.Name }
			}
		}
	}
	if !exact && voice!="" {
		if candidates==1 {
			speaker=voiceMatch.Chars[0].Name
		} else if candidates==0 && mouths==1 && speaker!="" && singleActor!="" {
			speaker=singleActor
		}
	}
	lipSeq,level:=r.voiceSample()
	for name:=range names {
		if anim:=r.stageAnimations[name].face;anim!=nil {
			anim.Tick(&speaker,voice!="" && r.voicePlaying,lipSeq,level)
		}
	}
}

type animatedStageSource struct {
	r *Runtime
}

func (s animatedStageSource) Image(name string) (*gfx.Image,bool) {
	if strings.HasPrefix(name,"~minori-movie:") {
		img:=s.r.layerMovieFrames[strings.TrimPrefix(name,"~minori-movie:")]
		return img,img!=nil
	}
	if s.r.Vfs == nil { return nil,false }
	if s.r.fxStore == nil {
		s.r.fxStore=imagefx.NewFxResourceStore(imagefx.ImageStoreFunc(func(name string)(*gfx.Image,imagefx.ResourceState){
			if img:=s.r.Vfs.Image(name);img!=nil { return img,imagefx.ResourceReady }
			return nil,imagefx.ResourceMissing
		}))
	}
	img,status:=s.r.fxStore.RequestImage(name)
	return img,status==imagefx.ResourceReady && img!=nil
}

func (s animatedStageSource) AnimationFrame(name string) string {
	a:=s.r.stageAnimations[name]
	if a==nil || a.clip==nil { return name }
	key,ok:=s.r.Vfs.SqzImage(imagefx.BaseName(name),a.clip,a.clip.FrameAt(a.ticks,TicksPerSecond))
	if !ok { return name }
	if _,fx,ok:=imagefx.Split(name);ok { return imagefx.Decorate(key,fx) }
	return key
}

func (s animatedStageSource) AnimationPosition(name string) (*stage.SwayFrame,bool) {
	a:=s.r.stageAnimations[name]
	if a==nil || a.clip==nil { return nil,false }
	return &stage.SwayFrame{Pos:a.clip.PositionAt(a.ticks,TicksPerSecond),Count:a.clip.FrameCount()},true
}

func (s animatedStageSource) FacePatches(name string) []stage.FacePatch {
	a:=s.r.stageAnimations[name]
	if a==nil || a.face==nil { return nil }
	var patches []stage.FacePatch
	add:=func(frame int32) {
		if frame<0 { return }
		key,x,y,w,h,ok:=s.r.Vfs.AniFrameImage(a.face.PNG,a.ani,int(frame))
		if !ok { return }
		if _,fx,ok:=imagefx.Split(name);ok { key=imagefx.Decorate(key,fx) }
		patches=append(patches,stage.FacePatch{Image:key,Rect:[4]float32{x,y,w,h}})
	}
	for _,actor:=range a.face.Chars {
		if actor.Eye.State>0 && actor.Eye.State<3 { add(actor.EyeFrames[actor.Eye.State]) }
		if actor.Mouth.State>0 && actor.Mouth.State<3 { add(actor.MouthFrames[actor.Mouth.State]) }
	}
	return patches
}

func (s animatedStageSource) MovieFrame(file string) (string,*gfx.Image) {
	key:=stage.LayerMovieKey(file)
	return "~minori-movie:"+key,s.r.layerMovieFrames[key]
}
