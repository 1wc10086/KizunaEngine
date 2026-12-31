// 剧本解释器的图形/动画/声音/影片/窗口类指令
// (对应 Rust crates/avg32/src/scenario.rs 的后半部分)。

package runtime

import (
	"fmt"

	"kizuna/enginego/brand/avg32/ard"
	"kizuna/enginego/brand/avg32/buffer"
	"kizuna/enginego/brand/avg32/cursor"
	"kizuna/enginego/brand/avg32/effect"
	"kizuna/enginego/brand/avg32/nls"
	"kizuna/enginego/brand/avg32/pdtmgr"
)

// graphicsLoad 是 0x0b 图片装载。
func (s *Scenario) graphicsLoad(sys *System) bool {
	sys.MesHide()
	subcommand := s.byte()
	switch subcommand {
	case 0x01, 0x03, 0x05:
		name := s.text(sys)
		index := s.value(sys)
		e := sys.CopySel(index)
		sys.SnrLoadEffect(name, &e)
		s.startEffect(sys, e)
	case 0x02, 0x04, 0x06:
		name := s.text(sys)
		var values [15]int32
		for i := range values {
			values[i] = s.value(sys)
		}
		e := effect.Effect{
			Sx1: values[0], Sy1: values[1], Sx2: values[2], Sy2: values[3],
			Dx: values[4], Dy: values[5],
			StepTime: uint32(max32(values[6], 0)),
			Cmd:      values[7],
			Mask:     values[8],
			Arg1:     values[9],
			Arg2:     values[10],
			Arg3:     values[11],
			Step:     values[12],
			Arg5:     values[13],
			Arg6:     values[14],
			SrcPdt:   1,
			DstPdt:   0,
		}
		sys.SnrLoadEffect(name, &e)
		s.startEffect(sys, e)
	case 0x09, 0x10, 0x54:
		name := s.text(sys)
		buf := s.value(sys)
		sys.SnrLoadFile(name, buf)
	case 0x11:
		s.text(sys)
	case 0x13:
	case 0x22, 0x24:
		count := s.byte()
		var name []byte
		if subcommand == 0x22 {
			base := s.text(sys)
			sys.SnrMultiLoadFile(base)
			name = base
		} else {
			base := s.value(sys)
			sys.SnrMultiLoadPdt(base)
			name = nil
		}
		index := s.value(sys)
		e := sys.CopySel(index)
		for i := byte(0); i < count; i++ {
			method := s.byte()
			layer := s.text(sys)
			if len(layer) > 0 {
				name = layer
			}
			switch method {
			case 0x01:
				sys.SnrLoadCopy(name, pdtmgr.Full(), 0, 0, 1, method)
			case 0x02:
				preset := s.value(sys)
				pe := sys.CopySel(preset)
				sys.SnrLoadCopy(name, pdtmgr.NewRect(pe.Sx1, pe.Sy1, pe.Sx2, pe.Sy2), pe.Dx, pe.Dy, 1, method)
			case 0x03, 0x04:
				rect := s.rect(sys)
				dx, dy := s.value(sys), s.value(sys)
				if method == 0x04 {
					// 第四个值在所有已知修订版里都没用到,但仍要消费。
					s.value(sys)
				}
				sys.SnrLoadCopy(name, rect, dx, dy, 1, method)
			default:
				sys.Warn(fmt.Sprintf("0x0b:%#04x layer method %#04x", subcommand, method))
			}
		}
		sys.SnrCommitMulti()
		s.startEffect(sys, e)
	case 0x30:
	case 0x31, 0x32:
		s.value(sys)
	case 0x33:
		index := s.value(sys)
		sys.Flags.SetValue(index, sys.MacroCount())
	case 0x50:
		sys.SnrCopy(pdtmgr.Full(), 0, 0, 0, pdtmgr.HidePDT, 0)
	case 0x52:
		index := s.value(sys)
		e := sys.CopySel(index)
		e.SrcPdt = pdtmgr.HidePDT
		sys.SnrCommitMulti()
		s.startEffect(sys, e)
	default:
		sys.Warn(fmt.Sprintf("0x0b subcommand %#04x", subcommand))
	}
	s.cmd = 0
	return false
}

// animationCommand 是 0x0c 动画。
func (s *Scenario) animationCommand(sys *System) bool {
	if s.anmFlag {
		if sys.AnimationExec() {
			s.anmFlag = false
			s.cmd = 0
		}
		return true
	}
	subcommand := s.byte()
	switch subcommand {
	case 0x10, 0x16, 0x18:
		name := s.name(sys)
		seen := int32(0)
		if subcommand != 0x18 {
			seen = s.value(sys)
		}
		if subcommand != 0x10 {
			s.value(sys)
			s.value(sys)
		}
		if sys.AnimationSetup(name, seen) {
			s.anmFlag = true
		} else {
			s.cmd = 0
		}
	case 0x12, 0x30:
		name := s.name(sys)
		for s.peek() != 0 {
			seen := s.value(sys)
			sys.MultiAnimationSetup(name, seen)
		}
		s.Pos++
		if subcommand == 0x30 {
			s.multiAnm = -1
		} else {
			s.multiAnm = 1
		}
		s.cmd = 0
	case 0x13:
		s.cmd = 0
	case 0x20, 0x24:
		s.text(sys)
		for s.peek() != 0 {
			seen := s.value(sys)
			sys.MultiAnimationStop(seen)
		}
		s.Pos++
		s.cmd = 0
	case 0x21, 0x25:
		sys.MultiAnimationClear()
		s.multiAnm = 0
		s.cmd = 0
	default:
		sys.Warn(fmt.Sprintf("0x0c subcommand %#04x", subcommand))
		s.cmd = 0
	}
	return true
}

// soundCommand 是 0x0e:BGM、音效、语音和影片。
func (s *Scenario) soundCommand(sys *System) bool {
	if s.soundWait != 0 {
		playing := false
		switch s.soundWait {
		case 0x02, 0x06:
			playing = sys.Sound.BgmPlaying()
		case 0x20:
			playing = sys.Sound.KoePlaying()
		case 0x34, 0x35:
			playing = sys.Sound.WavPlaying()
		case 0x52, 0x53, 0x54, 0x55:
			cancellable := s.soundWait == 0x53 || s.soundWait == 0x55
			now := sys.Now()
			if s.Movie != nil {
				if err := s.Movie.Tick(sys.Gfx, now); err != nil {
					sys.Warn("movie Cinepak: " + err.Error())
					s.Movie.Stop()
				}
				if cancellable && (sys.Mouse.Button(now) || sys.CheckSkip()) {
					s.Movie.Stop()
				}
				playing = s.Movie.Active
			}
		}
		skipping := sys.CheckSkip() && s.soundWait != 0x52 && s.soundWait != 0x54
		if !playing || skipping {
			if s.soundWait >= 0x52 && s.soundWait <= 0x55 {
				s.Movie = nil
				sys.Sound.MovieStop()
			}
			s.cmd = 0
			s.soundWait = 0
		}
		return true
	}
	subcommand := s.byte()
	// 淡入长度:DirectSound 的 BGM 是 n*40ms,CD 音轨是五倍。
	unit := int32(200)
	if sys.Ini().MusicType == 2 {
		unit = 40
	}
	fade := func(value int32) uint32 {
		return uint32(max32(value, 0)) * uint32(unit)
	}
	switch {
	case subcommand >= 0x01 && subcommand <= 0x03:
		name := s.name(sys)
		sys.BgmPlay(name, subcommand == 0x01, 0)
		if subcommand == 0x02 {
			s.soundWait = subcommand
			return true
		}
	case subcommand >= 0x05 && subcommand <= 0x07:
		name := s.name(sys)
		time := s.value(sys)
		sys.BgmPlay(name, subcommand == 0x05, fade(time))
		if subcommand == 0x06 {
			s.soundWait = subcommand
			return true
		}
	case subcommand == 0x10:
		time := s.value(sys)
		sys.Sound.BgmStop(fade(time))
	case subcommand == 0x11 || subcommand == 0x12 || subcommand == 0x16:
		sys.Sound.BgmStop(0)
	case subcommand >= 0x20 && subcommand <= 0x22:
		id := s.value(sys)
		if subcommand == 0x22 {
			s.value(sys)
		}
		sys.KoePlay(id)
		// #KOE_TEXT_TYPE:带语音的行只听不看。
		if sys.Ini().Value("KOE_TEXT_TYPE") != 0 && sys.Sound.KoePlaying() &&
			(s.peek() == 0xfe || s.peek() == 0xff) {
			s.Pos++
			if sys.Version >= 1714 {
				s.Pos += 4
			}
			s.text(sys)
			if s.peek() == 0x01 {
				s.Pos++
			}
		}
		if subcommand == 0x20 {
			s.soundWait = subcommand
			return true
		}
	case subcommand >= 0x30 && subcommand <= 0x35:
		name := s.name(sys)
		var channel *int32
		if subcommand == 0x31 || subcommand == 0x33 || subcommand == 0x35 {
			value := s.value(sys)
			channel = &value
		}
		sys.WavPlay(name, subcommand == 0x32 || subcommand == 0x33, channel)
		if subcommand == 0x34 || subcommand == 0x35 {
			s.soundWait = subcommand
			return true
		}
	case subcommand == 0x36 || subcommand == 0x38:
		sys.Sound.WavStop(nil)
	case subcommand == 0x37 || subcommand == 0x39:
		channel := s.value(sys)
		sys.Sound.WavStop(&channel)
	case subcommand == 0x40 || subcommand == 0x44:
		index := s.value(sys)
		sys.PlaySE(index)
	case subcommand >= 0x50 && subcommand <= 0x55:
		name := s.name(sys)
		if subcommand >= 0x54 {
			s.text(sys)
		}
		rect := s.rect(sys)
		cancellable := subcommand == 0x53 || subcommand == 0x55
		s.startMovie(sys, name, subcommand == 0x51, rect, cancellable)
		if subcommand >= 0x52 && s.Movie != nil {
			s.soundWait = subcommand
			return true
		}
	case subcommand == 0x60:
	default:
		sys.Warn(fmt.Sprintf("0x0e subcommand %#04x", subcommand))
	}
	s.cmd = 0
	return true
}

// startMovie 解析影片文件并登记播放请求。
func (s *Scenario) startMovie(sys *System, name string, looped bool, rect pdtmgr.Rect, cancellable bool) {
	path, ok := s.resolveMoviePath(sys, name)
	if !ok {
		sys.Warn("movie " + name + " not found")
		return
	}
	if rect.X2 <= rect.X1 || rect.Y2 <= rect.Y1 {
		rect = pdtmgr.Full()
	}
	sys.Sound.MovieStop()
	s.movieSerial++
	s.Movie = &moviePlayer{
		Path:    path,
		Rect:    rect,
		Looped:  looped,
		KeySkip: cancellable,
		Serial:  s.movieSerial,
		Active:  true,
	}
	s.Movie.tryCinepak(sys)
}

// TickBackground 推进脚本背后的非阻塞影片。
func (s *Scenario) TickBackground(sys *System) {
	if s.soundWait == 0 && s.Movie != nil {
		if err := s.Movie.Tick(sys.Gfx, sys.Now()); err != nil {
			sys.Warn("movie Cinepak: " + err.Error())
			s.Movie.Stop()
		}
		if !s.Movie.Active {
			s.Movie = nil
			sys.Sound.MovieStop()
		}
	}
}

// fade 是 0x13 经颜色的整屏淡入淡出。
func (s *Scenario) fade(sys *System) bool {
	if s.fadeCmd != 0 {
		now := sys.Now()
		if now-s.fadePrev >= s.fadeStep || sys.CheckSkip() {
			s.fadePrev = now
			sys.SnrScreenFade(s.fadeCmd, s.fadeCount, s.fadeColour)
			s.fadeCount++
			if s.fadeCount >= 16 {
				sys.SnrFillRect(pdtmgr.Full(), 3, s.fadeColour)
				sys.Mouse.StartPdtDraw()
				s.fadeCmd = 0
				s.cmd = 0
				return false
			}
		}
		return !sys.CheckSkip()
	}
	sys.MesHide()
	s.fadeCount = 0
	subcommand := s.byte()
	s.fadeCmd = subcommand
	s.fadePrev = sys.Now()
	sys.Mouse.StartPdtDraw()
	defaultTime := uint64(max32(sys.Ini().DefaultFadeTime, 0))
	table := func(index int32) [3]int32 { return sys.Ini().FadeTable[clamp32(index, 0, 15)] }
	switch subcommand {
	case 0x01, 0x02:
		index := s.value(sys)
		if subcommand == 0x02 {
			s.fadeStep = uint64(max32(s.value(sys), 0))
		} else {
			s.fadeStep = defaultTime
		}
		s.fadeColour = table(index)
		sys.SnrFillRect(pdtmgr.Full(), 1, s.fadeColour)
	case 0x03, 0x04:
		s.fadeColour = s.colour(sys)
		if subcommand == 0x04 {
			s.fadeStep = uint64(max32(s.value(sys), 0))
		} else {
			s.fadeStep = defaultTime
		}
		sys.SnrFillRect(pdtmgr.Full(), 1, s.fadeColour)
	case 0x10:
		index := s.value(sys)
		s.fadeStep = 0
		s.fadeColour = table(index)
		s.fadeCount = 15
	case 0x11:
		s.fadeColour = s.colour(sys)
		s.fadeStep = 0
		s.fadeCount = 15
	default:
		sys.Warn(fmt.Sprintf("0x13 subcommand %#04x", subcommand))
		s.fadeCmd = 0
		s.cmd = 0
	}
	s.multiAnm = 0
	return false
}

// wait 是 0x19 定时等待。
func (s *Scenario) wait(sys *System) bool {
	now := sys.Now()
	if s.waitCmd != 0 {
		skip := sys.CheckSkip()
		elapsed := now - s.waitBase
		sinceBase := uint64(max32(sys.Timer(), 0))
		done := false
		switch s.waitCmd {
		case 0x01:
			done = skip || elapsed >= s.waitTime
		case 0x04:
			done = skip || sinceBase >= s.waitTime
		case 0x02, 0x05:
			reached := elapsed
			if s.waitCmd == 0x05 {
				reached = sinceBase
			}
			if reached >= s.waitTime {
				sys.Flags.SetValue(s.waitCancel, 0)
				done = true
			} else if skip || sys.Mouse.Button(now) {
				sys.Flags.SetValue(s.waitCancel, 1)
				done = true
			}
		default:
			done = true
		}
		if done {
			s.cmd = 0
			s.waitCmd = 0
		}
		return true
	}
	s.waitCmd = s.byte()
	switch s.waitCmd {
	case 0x01, 0x02:
		sys.Mouse.StartPdtDraw()
		s.waitTime = uint64(max32(s.value(sys), 0))
		if s.waitCmd == 0x02 {
			s.waitCancel = s.value(sys)
		}
		s.waitBase = now
	case 0x04, 0x05:
		sys.Mouse.StartPdtDraw()
		s.waitTime = uint64(max32(s.value(sys), 0))
		if s.waitCmd == 0x05 {
			s.waitCancel = s.value(sys)
		}
	case 0x03:
		sys.ResetTimer()
		s.waitCmd = 0
		s.cmd = 0
	case 0x06:
		index := s.value(sys)
		sys.Flags.SetValue(index, sys.Timer())
		s.waitCmd = 0
		s.cmd = 0
	case 0x10, 0x11, 0x12, 0x13:
		s.waitCmd = 0
		s.cmd = 0
	default:
		sys.Warn(fmt.Sprintf("0x19 subcommand %#04x", s.waitCmd))
		s.waitCmd = 0
		s.cmd = 0
	}
	return true
}

// graphics 是 0x64/0x67-0x6a 缓冲绘制。
func (s *Scenario) graphics(sys *System) bool {
	sys.MesHide()
	version := sys.Version
	switch s.cmd {
	case 0x64:
		subcommand := s.byte()
		switch subcommand {
		case 0x02, 0x04, 0x10, 0x15:
			rect := s.rect(sys)
			buf := s.value(sys)
			colour := s.colour(sys)
			switch subcommand {
			case 0x02:
				sys.SnrClearRect(rect, buf, colour)
			case 0x04:
				sys.Gfx.DrawRectLine(rect, buf, colour)
			case 0x10:
				sys.Gfx.ColorMask(rect, buf, colour)
			default:
				count := s.value(sys)
				sys.SnrFadeColor(rect, buf, colour, count)
			}
		case 0x07, 0x11, 0x12, 0x20:
			rect := s.rect(sys)
			buf := s.value(sys)
			switch subcommand {
			case 0x07:
				sys.Gfx.Invert(rect, buf)
			case 0x11:
				sys.SnrFadeColor(rect, buf, [3]int32{0, 0, 0}, 0x80)
			case 0x12:
				sys.SnrFadeColor(rect, buf, [3]int32{0, 0, 0}, 0xc0)
			default:
				sys.Gfx.Monochrome(rect, buf)
			}
		case 0x30:
			sourceRect := s.rect(sys)
			source := s.value(sys)
			destinationRect := s.rect(sys)
			destination := s.value(sys)
			sys.Gfx.StretchCopy(sourceRect, source, destinationRect, destination)
		case 0x32:
			e := effect.Effect{
				Sx1: s.value(sys), Sy1: s.value(sys), Sx2: s.value(sys), Sy2: s.value(sys),
				Arg3: s.value(sys), Arg4: s.value(sys), Arg5: s.value(sys), Arg6: s.value(sys),
				SrcPdt: s.value(sys),
				Dx:     s.value(sys), Dy: s.value(sys),
				Arg1: s.value(sys), Arg2: s.value(sys),
				DstPdt: s.value(sys),
				Step:   s.value(sys),
				Cmd:    9999,
			}
			e.StepTime = uint32(max32(s.value(sys), 0))
			e.Sx1 = clamp32(e.Sx1, 0, 639)
			e.Sx2 = clamp32(e.Sx2, 0, 639)
			e.Sy1 = clamp32(e.Sy1, 0, 479)
			e.Sy2 = clamp32(e.Sy2, 0, 479)
			s.startEffect(sys, e)
		default:
			sys.Warn(fmt.Sprintf("0x64 subcommand %#04x", subcommand))
		}
		s.cmd = 0
		return false
	case 0x67:
		subcommand := s.byte()
		switch subcommand {
		case 0x00:
			rect := s.rect(sys)
			source := s.value(sys)
			s.value(sys)
			sys.Gfx.CopyBackBuffer(rect, source, true)
		case 0x01, 0x02, 0x08:
			rect := s.rect(sys)
			source := s.value(sys)
			dx, dy := s.value(sys), s.value(sys)
			destination := s.value(sys)
			hasFlag := true
			if subcommand == 0x01 {
				hasFlag = version >= 1704
			} else if subcommand == 0x02 {
				hasFlag = version >= 1613
			}
			var flag int32
			if hasFlag {
				flag = s.value(sys)
			}
			switch subcommand {
			case 0x01:
				sys.SnrCopy(rect, source, dx, dy, destination, flag)
			case 0x02:
				sys.SnrMaskCopy(rect, source, dx, dy, destination, flag)
			default:
				sys.Gfx.CopyWithMask(rect, source, dx, dy, destination, flag)
			}
		case 0x03:
			rect := s.rect(sys)
			source := s.value(sys)
			dx, dy := s.value(sys), s.value(sys)
			destination := s.value(sys)
			key := s.colour(sys)
			sys.SnrColorKeyCopy(rect, source, dx, dy, destination, key)
		case 0x05:
			rect := s.rect(sys)
			source := s.value(sys)
			dx, dy := s.value(sys), s.value(sys)
			destination := s.value(sys)
			sys.SnrSwap(rect, source, dx, dy, destination)
		case 0x11, 0x12:
			source := s.value(sys)
			destination := s.value(sys)
			hasFlag := true
			if subcommand == 0x11 {
				hasFlag = version >= 1704
			} else {
				hasFlag = version >= 1613
			}
			var flag int32
			if hasFlag {
				flag = s.value(sys)
			}
			if subcommand == 0x11 {
				sys.SnrAllCopy(source, destination, flag)
			} else {
				sys.SnrMaskCopy(pdtmgr.Full(), source, 0, 0, destination, flag)
			}
		case 0x20, 0x21, 0x22:
			variable := s.value(sys)
			number := sys.Flags.Value(variable)
			ox, oy := s.value(sys), s.value(sys)
			sw, sh := s.value(sys), s.value(sys)
			stepX, stepY := s.value(sys), s.value(sys)
			source := s.value(sys)
			tx, ty := s.value(sys), s.value(sys)
			cellX, cellY := s.value(sys), s.value(sys)
			count := s.value(sys)
			zeroPadded := s.value(sys) != 0
			destination := s.value(sys)
			var extra [3]int32
			hasExtra := false
			if subcommand == 0x21 {
				extra = [3]int32{s.value(sys), 0, 0}
				hasExtra = true
			} else if subcommand == 0x22 {
				extra = s.colour(sys)
				hasExtra = true
			}
			for cell := max32(count, 0) - 1; cell >= 0; cell-- {
				digit := ((number % 10) + 10) % 10
				rect := pdtmgr.NewRect(
					ox+stepX*digit, oy+stepY*digit,
					ox+stepX*digit+sw-1, oy+stepY*digit+sh-1,
				)
				dx, dy := tx+cellX*cell, ty+cellY*cell
				switch {
				case subcommand == 0x21 && hasExtra:
					sys.SnrMaskCopy(rect, source, dx, dy, destination, extra[0])
				case subcommand == 0x22 && hasExtra:
					sys.SnrColorKeyCopy(rect, source, dx, dy, destination, extra)
				default:
					sys.SnrCopy(rect, source, dx, dy, destination, 0)
				}
				number /= 10
				if number == 0 && !zeroPadded {
					break
				}
			}
		default:
			sys.Warn(fmt.Sprintf("0x67 subcommand %#04x", subcommand))
		}
		s.cmd = 0
		return false
	case 0x68:
		return s.flash(sys)
	case 0x69:
		s.byte()
		direction := int32(s.byte())
		rect := s.rect(sys)
		lines := s.value(sys)
		speed := s.value(sys)
		e := effect.Effect{
			Sx1: rect.X1, Sy1: rect.Y1, Sx2: rect.X2, Sy2: rect.Y2,
			Arg4: direction, Arg5: speed, Arg6: lines,
			Step: 8, SrcPdt: 1, DstPdt: 0, StepTime: 1, Cmd: 1000,
		}
		s.startEffect(sys, e)
		s.cmd = 0
		return false
	default:
		return s.endingCommand(sys)
	}
}

// flash 是 0x68 闪光/整屏填充。
func (s *Scenario) flash(sys *System) bool {
	if s.flashCount != 0 {
		now := sys.Now()
		if s.flashCount&1 != 0 {
			sys.SnrCopy(pdtmgr.Full(), pdtmgr.HidePDT, 0, 0, 0, 0)
			s.flashBase = now
			s.flashCount--
			if s.flashCount == 0 {
				s.cmd = 0
				return false
			}
		} else if now-s.flashBase >= s.flashTime || sys.CheckSkip() {
			sys.SnrFillRect(pdtmgr.Full(), 0, s.flashColour)
			s.flashCount--
		}
		return true
	}
	switch s.byte() {
	case 0x01:
		buf := s.value(sys)
		colour := s.colour(sys)
		sys.SnrFillRect(pdtmgr.Full(), buf, colour)
		s.cmd = 0
	case 0x10:
		s.flashColour = s.colour(sys)
		s.flashTime = uint64(max32(s.value(sys), 0))
		s.flashCount = max32(s.value(sys), 0) * 2
		if s.flashCount != 0 {
			sys.SnrCopy(pdtmgr.Full(), 0, 0, 0, pdtmgr.HidePDT, 0)
			sys.SnrFillRect(pdtmgr.Full(), 0, s.flashColour)
			s.flashCount--
			s.flashBase = sys.Now()
		} else {
			s.cmd = 0
		}
		return true
	default:
		sys.Warn(fmt.Sprintf("0x68 subcommand %#04x", s.cmd))
		s.cmd = 0
	}
	return false
}

// endingCommand 是 0x6a 片尾滚动/幻灯片。
func (s *Scenario) endingCommand(sys *System) bool {
	if !s.ending.active {
		mode := s.byte()
		s.ending = ending{cmd: mode}
		switch mode {
		case 0x10, 0x20, 0x30:
			s.ending.align = s.byte()
			count := s.byte()
			s.ending.x = s.value(sys)
			s.ending.wait = s.value(sys)
			s.ending.pixel = max32(s.value(sys), 1)
			if mode == 0x30 {
				s.ending.cancel = s.value(sys)
			}
			for i := byte(0); i < count; i++ {
				file := s.text(sys)
				spacing := s.value(sys)
				var image *buffer.PdtBuffer
				width, height := int32(0), int32(0)
				if len(file) > 0 && file[0] != '?' && file[0] != '*' {
					if decoded := sys.LoadImage(nls.Decode(file)); decoded != nil {
						image = buffer.FromImage(decoded)
						width, height = int32(decoded.Width), int32(decoded.Height)
					}
				}
				s.ending.offsets = append(s.ending.offsets, s.ending.total)
				s.ending.total += height + spacing
				s.ending.sizes = append(s.ending.sizes, [2]int32{width, height})
				s.ending.files = append(s.ending.files, file)
				s.ending.images = append(s.ending.images, image)
			}
			s.Pos++
			sys.SnrCopy(pdtmgr.Full(), 0, 0, 0, 1, 0)
			s.ending.active = true
			s.ending.time = sys.Now()
		case 0x03, 0x04:
			count := s.byte()
			s.value(sys)
			s.value(sys)
			for i := byte(0); i < count; i++ {
				file := s.text(sys)
				wait := s.value(sys)
				s.ending.files = append(s.ending.files, file)
				s.ending.offsets = append(s.ending.offsets, wait)
			}
			s.Pos++
			if len(s.ending.files) > 0 {
				s.showImmediately(sys, s.ending.files[0])
			}
			s.ending.time = sys.Now()
			if len(s.ending.offsets) > 0 {
				s.ending.wait = s.ending.offsets[0]
			}
			s.ending.active = true
		case 0x05:
			s.cmd = 0
			return false
		default:
			sys.Warn(fmt.Sprintf("0x6a mode %#04x", mode))
			s.cmd = 0
			return false
		}
		return true
	}
	now := sys.Now()
	if s.ending.cmd == 0x10 || s.ending.cmd == 0x20 || s.ending.cmd == 0x30 {
		if s.ending.cmd == 0x30 && (sys.Mouse.Button(now) || sys.CheckSkip()) {
			sys.Flags.SetValue(s.ending.cancel, 1)
			s.ending = ending{}
			s.cmd = 0
			return true
		}
		if now-s.ending.time < uint64(max32(s.ending.wait, 0)) {
			return true
		}
		s.ending.time = now
		for index := range s.ending.files {
			width, height := s.ending.sizes[index][0], s.ending.sizes[index][1]
			line := s.ending.line - s.ending.offsets[index]
			if line >= 0 && line-height < 480 {
				x := s.ending.x
				if s.ending.align == 1 {
					x -= width / 2
				} else if s.ending.align == 3 {
					x -= width
				}
				y := int32(479) - line
				if s.ending.images[index] == nil && width > 0 {
					name := nls.Decode(s.ending.files[index])
					if decoded := sys.LoadImage(name); decoded != nil {
						s.ending.images[index] = buffer.FromImage(decoded)
					}
				}
				if image := s.ending.images[index]; image != nil {
					pixel := s.ending.pixel
					area := pdtmgr.NewRect(x, y, x+width-1, y+height+pixel-1)
					sys.Gfx.Copy(area, 1, x, y, 2, 0)
					sys.Gfx.MaskCopyFrom(image, pdtmgr.NewRect(0, 0, width-1, height-1), x, y, 2, 0)
					sys.Gfx.Copy(area, 2, x, y, 0, 0)
				}
			} else {
				s.ending.images[index] = nil
			}
		}
		s.ending.line += s.ending.pixel
		if s.ending.line >= s.ending.total {
			sys.Flags.SetValue(s.ending.cancel, 0)
			s.ending = ending{}
			s.cmd = 0
		}
	} else {
		if now-s.ending.time < uint64(max32(s.ending.wait, 0)) && !sys.CheckSkip() {
			return true
		}
		s.ending.time = now
		s.ending.line++
		if int(s.ending.line) >= len(s.ending.files) {
			s.ending = ending{}
			s.cmd = 0
		} else {
			index := int(s.ending.line)
			file := s.ending.files[index]
			s.showImmediately(sys, file)
			s.ending.wait = s.ending.offsets[index]
		}
	}
	return true
}

// showImmediately 用 2 号过渡直接显示一张图。
func (s *Scenario) showImmediately(sys *System, name []byte) {
	e := effect.Effect{Sx2: 639, Sy2: 479, Cmd: 2, SrcPdt: 1, DstPdt: 0}
	sys.SnrLoadEffect(name, &e)
	s.startEffect(sys, e)
}

// areaControl 是 0x6c 点击区域(.ARD 地图)。
func (s *Scenario) areaControl(sys *System) bool {
	switch subcommand := s.byte(); subcommand {
	case 0x02:
		cursorName := s.name(sys)
		name := s.name(sys)
		sys.Cursor = nil
		if bytes, err := sys.Game.Resources.Read("CUR", cursorName); err == nil {
			if parsed, err := cursor.Parse(bytes); err == nil {
				sys.Cursor = parsed
			}
		}
		for i := range s.areaEnabled {
			s.areaEnabled[i] = true
		}
		if bytes, err := sys.Game.Resources.Read("ARD", name); err == nil {
			if parsed, err := ard.Parse(bytes); err == nil {
				s.area = parsed
			} else {
				sys.Warn("ARD " + name + ": " + err.Error())
				s.area = nil
			}
		} else {
			s.area = nil
		}
	case 0x03:
		s.area = nil
		for i := range s.areaEnabled {
			s.areaEnabled[i] = true
		}
		sys.Cursor = nil
	case 0x04, 0x05:
		areaIndex := s.value(sys)
		buttonIndex := s.value(sys)
		now := sys.Now()
		x, y, flag := sys.Mouse.State(now)
		if subcommand == 0x04 {
			sys.Flags.SetValue(buttonIndex, boolInt(flag > 0))
			area := int32(0)
			if flag == 0 {
				area = s.areaFind(x, y)
			}
			sys.Flags.SetValue(areaIndex, area)
		} else {
			sys.Flags.SetValue(buttonIndex, flag)
			sys.Flags.SetValue(areaIndex, s.areaFind(x, y))
		}
	case 0x10:
		area := s.value(sys)
		if area >= 0 && int(area) < len(s.areaEnabled) {
			s.areaEnabled[area] = false
		}
	case 0x11:
		area := s.value(sys)
		if area >= 0 && int(area) < len(s.areaEnabled) {
			s.areaEnabled[area] = true
		}
	case 0x15:
		x, y := s.value(sys), s.value(sys)
		index := s.value(sys)
		sys.Flags.SetValue(index, s.areaFind(x, y))
	case 0x20:
		s.value(sys)
		s.value(sys)
	default:
		sys.Warn(fmt.Sprintf("0x6c subcommand %#04x", subcommand))
	}
	s.cmd = 0
	return true
}

func (s *Scenario) areaFind(x, y int32) int32 {
	if s.area == nil {
		return 0
	}
	area := int32(s.area.AreaAt(x, y))
	if s.areaEnabled[area] {
		return area
	}
	return 0
}

// mouseControl 是 0x6d 鼠标状态。
func (s *Scenario) mouseControl(sys *System) bool {
	now := sys.Now()
	switch subcommand := s.byte(); subcommand {
	case 0x01:
		x, y, flag := sys.Mouse.State(now)
		if flag != -1 {
			xi, yi, fi := s.value(sys), s.value(sys), s.value(sys)
			sys.Flags.SetValue(xi, x)
			sys.Flags.SetValue(yi, y)
			sys.Flags.SetValue(fi, flag)
			s.cmd = 0
		} else {
			s.Pos--
		}
		return true
	case 0x02:
		xi, yi, fi := s.value(sys), s.value(sys), s.value(sys)
		x, y, flag := sys.Mouse.State(now)
		sys.Flags.SetValue(xi, x)
		sys.Flags.SetValue(yi, y)
		sys.Flags.SetValue(fi, flag)
	case 0x03:
		sys.Mouse.Flush()
	case 0x20:
		sys.Mouse.Visible = false
	case 0x21:
		sys.Mouse.Visible = true
	default:
		sys.Warn(fmt.Sprintf("0x6d subcommand %#04x", subcommand))
	}
	s.cmd = 0
	return true
}

// cgMode 是 0x6e 鉴赏模式(MODE.CGM)。
func (s *Scenario) cgMode(sys *System) bool {
	switch subcommand := s.byte(); subcommand {
	case 0x01:
		index := s.value(sys)
		sys.Flags.SetValue(index, sys.Cgm.Total())
	case 0x02:
		index := s.value(sys)
		sys.Flags.SetValue(index, sys.Cgm.SeenCount(sys.Flags))
	case 0x03:
		index := s.value(sys)
		sys.Flags.SetValue(index, sys.Cgm.Percentage(sys.Flags))
	case 0x04:
		if s.autoCgMode(sys) {
			s.value(sys)
		} else {
			s.Pos--
			return true
		}
	case 0x05:
		number := s.value(sys)
		nameIndex := s.value(sys)
		flagIndex := s.value(sys)
		entry := sys.Cgm.Entry(sys.Flags.Value(number))
		if entry != nil {
			sys.Flags.SetString(nameIndex, []byte(entry.Name))
			sys.Flags.SetValue(flagIndex, entry.Flag)
		} else {
			sys.Flags.SetString(nameIndex, nil)
			sys.Flags.SetValue(flagIndex, 0)
		}
	default:
		sys.Warn(fmt.Sprintf("0x6e subcommand %#04x", subcommand))
	}
	s.cmd = 0
	return true
}

// autoCgMode 每次点击展示一张已解锁 CG;全部看完返回 true。
func (s *Scenario) autoCgMode(sys *System) bool {
	now := sys.Now()
	if s.autoModeCount == -1 || sys.Mouse.Button(now) || sys.CheckSkip() {
		for {
			s.autoModeCount++
			if s.autoModeCount >= sys.Cgm.Total() {
				s.autoModeCount = -1
				return true
			}
			if sys.Cgm.Seen(s.autoModeCount, sys.Flags) {
				name := ""
				if entry := sys.Cgm.Entry(s.autoModeCount); entry != nil {
					name = entry.Name
				}
				e := sys.CopySel(0)
				sys.SnrLoadEffect([]byte(name), &e)
				s.startEffect(sys, e)
				break
			}
		}
	}
	return false
}

// windowConfig 是 0x70 消息窗颜色与样式。
func (s *Scenario) windowConfig(sys *System) bool {
	switch subcommand := s.byte(); subcommand {
	case 0x01:
		indices := [4]int32{s.value(sys), s.value(sys), s.value(sys), s.value(sys)}
		config := sys.Ini()
		values := [4]int32{config.WinColorFlag, config.WinColor[0], config.WinColor[1], config.WinColor[2]}
		for i, index := range indices {
			sys.Flags.SetValue(index, values[i])
		}
	case 0x02:
		flag := s.value(sys)
		colour := s.colour(sys)
		sys.SetWindowColour(flag, colour)
	case 0x03, 0x05:
		index := s.value(sys)
		key := "WINDOW_MOVE_BOX"
		if subcommand == 0x05 {
			key = "WINDOW_CLEAR_BOX"
		}
		sys.Flags.SetValue(index, sys.Ini().Value(key))
	case 0x04, 0x06:
		value := s.value(sys)
		key := "WINDOW_MOVE_BOX"
		if subcommand == 0x06 {
			key = "WINDOW_CLEAR_BOX"
		}
		sys.IniMut().SetValue(key, value)
	case 0x10:
		index := s.value(sys)
		style := sys.Mes.Style - 1
		if sys.Mes.StyleForce != 0 {
			style = sys.Mes.StyleForce
		}
		sys.Flags.SetValue(index, style)
	case 0x11:
		style := s.value(sys)
		sys.ChangeWindowStyle(style)
	default:
		sys.Warn(fmt.Sprintf("0x70 subcommand %#04x", subcommand))
	}
	s.cmd = 0
	return true
}

// windowPosition 是 0x72 窗口位置。
func (s *Scenario) windowPosition(sys *System) bool {
	subcommand := s.byte()
	switch {
	case subcommand >= 0x01 && subcommand <= 0x05:
		xi, yi := s.value(sys), s.value(sys)
		config := sys.Ini()
		var x, y int32
		switch subcommand {
		case 0x01:
			x, y = config.WinX, config.WinY
		case 0x02:
			x, y = config.SubWinX, config.SubWinY
		case 0x03:
			x, y = config.SysWin[0], config.SysWin[1]
		case 0x04:
			x, y = config.SubPos[0], config.SubPos[1]
		default:
			x, y = config.Value("WINDOW_GRP_POS_X"), config.Value("WINDOW_GRP_POS_Y")
		}
		sys.Flags.SetValue(xi, x)
		sys.Flags.SetValue(yi, y)
	case subcommand >= 0x11 && subcommand <= 0x15:
		x, y := s.value(sys), s.value(sys)
		switch subcommand {
		case 0x11:
			sys.MesSetPos(x, y)
		case 0x12:
			sys.IniMut().SubWinX = x
			sys.IniMut().SubWinY = y
		case 0x13:
			sys.IniMut().SysWin = [2]int32{x, y}
		case 0x14:
			sys.IniMut().SubPos = [2]int32{x, y}
		default:
			sys.IniMut().SetValue("WINDOW_GRP_POS_X", x)
			sys.IniMut().SetValue("WINDOW_GRP_POS_Y", y)
		}
	default:
		sys.Warn(fmt.Sprintf("0x72 subcommand %#04x", subcommand))
	}
	s.cmd = 0
	return true
}

// systemValues 是 0x73 系统值(#MESSAGE_SIZE、#MSG_SPEED 等)。
func (s *Scenario) systemValues(sys *System) bool {
	subcommand := s.byte()
	switch {
	case subcommand == 0x01 || subcommand == 0x05:
		xi, yi := s.value(sys), s.value(sys)
		config := sys.Ini()
		var x, y int32
		if subcommand == 0x01 {
			x, y = config.MesX, config.MesY
		} else {
			x, y = config.FontX, config.FontY
		}
		sys.Flags.SetValue(xi, x)
		sys.Flags.SetValue(yi, y)
	case subcommand == 0x02:
		x, y := s.value(sys), s.value(sys)
		sys.MesSetSize(x, y)
	case subcommand == 0x06:
		x, y := s.value(sys), s.value(sys)
		sys.SetFontSize(x, y)
	case subcommand == 0x28 || subcommand == 0x2a:
		index := s.value(sys)
		speed := sys.Ini().MesWait
		if speed != 0 {
			sys.Flags.SetValue(index, speed-8)
		} else {
			sys.Flags.SetValue(index, 0)
		}
	case subcommand == 0x29 || subcommand == 0x2b:
		speed := max32(s.value(sys), 0)
		if speed != 0 {
			sys.IniMut().MesWait = speed + 8
		} else {
			sys.IniMut().MesWait = 0
		}
	case subcommand == 0x31:
		x, y := s.value(sys), s.value(sys)
		sys.MouseMove(x, y)
	case subcommand == 0x32 || subcommand == 0x34:
		s.value(sys)
	case (subcommand >= 0x10 && subcommand <= 0x27) || (subcommand >= 0x2c && subcommand <= 0x30) || subcommand == 0x33:
		get := subcommand&1 == 0 || subcommand == 0x33
		var key string
		switch subcommand {
		case 0x10, 0x11:
			key = "MOJI_COLOR"
		case 0x12, 0x13:
			key = "MSG_CANCEL"
		case 0x16, 0x17:
			key = "MOJI_KAGE"
		case 0x18, 0x19:
			key = "KAGE_COLOR"
		case 0x1a, 0x1b:
			key = "SEL_CANCEL"
		case 0x1c, 0x1d:
			key = "CTRL_KEY"
		case 0x1e, 0x1f:
			key = "SAVE_START"
		case 0x20, 0x21:
			key = "NVL_TEXT_OFF"
		case 0x22, 0x23:
			key = "FADE_TIME"
		case 0x24, 0x25:
			key = "CURSOR_MONO"
		case 0x26, 0x27:
			key = "COPY_WIND_SW"
		case 0x2c, 0x2d:
			key = "RETURN_KEY_WAIT"
		case 0x2e, 0x2f:
			key = "KOE_TEXT_TYPE"
		default:
			key = "GAME_SPECK_INIT"
		}
		if get {
			index := s.value(sys)
			var value int32
			switch key {
			case "MOJI_COLOR":
				value = sys.Ini().FontColor
			case "FADE_TIME":
				value = sys.Ini().DefaultFadeTime
			case "CTRL_KEY":
				if !sys.SkipEnabled {
					value = 1
				}
			default:
				value = sys.Ini().Value(key)
			}
			sys.Flags.SetValue(index, value)
		} else {
			value := s.value(sys)
			switch key {
			case "MOJI_COLOR":
				sys.IniMut().FontColor = value
			case "FADE_TIME":
				sys.IniMut().DefaultFadeTime = value
			case "CTRL_KEY":
				sys.SkipEnabled = value == 0
			}
			sys.IniMut().SetValue(key, value)
		}
	default:
		sys.Warn(fmt.Sprintf("0x73 subcommand %#04x", subcommand))
	}
	s.cmd = 0
	return true
}
