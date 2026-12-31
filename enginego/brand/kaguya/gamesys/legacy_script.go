package gamesys

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
)

func (s *Session) CurrentMovie() string { return s.moviePath }
func (s *Session) MovieSerial() int { return s.movieSerial }

// Unlike a title demo, a scripted OP/ED resumes at the instruction after
// the movie. On a missing optional movie the VM keeps its current PC.
func (s *Session) startMovie(name string) error {
	if isLegacyBoard(s.progress.product) && s.env.enabled(0x374) {
		return nil
	}
	for _, dir := range []string{"Movie", "MOVIE", "movie"} {
		folder := filepath.Join(s.root, dir)
		files, err := os.ReadDir(folder)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		for _, f := range files {
			if !f.IsDir() && strings.EqualFold(f.Name(), name+".mpg") {
				s.moviePath = filepath.Join(folder, f.Name())
				s.movieSerial++
				s.step = core.StepAwaitMovie
				return nil
			}
		}
	}
	return nil
}

func (s *Session) FinishMovie() (core.Step, error) {
	if s.step == core.StepAwaitMovie && s.moviePath != "" {
		s.moviePath = ""
		s.step = core.StepContinue
		return s.Run(4096)
	}
	return s.step, nil
}

func (s *Session) executeLegacy(in instruction) error {
	switch in.op {
	case 0x8c:
		if !s.menu.replaying {
			key := strings.ToLower(format.GameSysString(in.strings))
			s.progress.unlock(s.progress.byImage[key])
		}
	case 0x6d:
		// 6D 查询当前周目已执行的脚本。写入全局已读标记会让
		// 第一天的四次访问互相解锁，且分支读不到 result。
		if s.progress.product == "old-kiriya" {
			s.variables[51] = 0
			if s.visitedScenario(format.GameSysString(in.strings)) {
				s.variables[51] = 1
			}
		} else {
			s.markScript(format.GameSysString(in.strings)+".scr")
		}
	case 0x74:
		if len(in.args) != 4 {
			return fmt.Errorf("invalid layer reset")
		}
		layer := uint16(word(in.args, 0))
		if layer >= 2 && layer <= 4 {
			return s.executeVisual(instruction{op: 0x17, flags: layer+5})
		}
	case 0x5b:
		if s.progress.product == "old-train" {
			if len(in.args) != 4 {
				return errNativeData
			}
			// 5B 与普通赋值的两个半字顺序不同。低位是目标，高位是来源。
			pair := uint32(word(in.args, 0))
			dst, src := int32(pair&0xffff), int32(pair>>16)
			if int(dst) >= len(s.progress.global) || int(src) >= len(s.progress.global) {
				return errNativeData
			}
			switch in.flags {
			case 3:
				s.variables[dst] = s.variables[src]
			case 9:
				s.variables[dst] = s.progress.global[src]
			case 6:
				if !s.menu.replaying {
					s.progress.global[dst], s.progress.globalDirty = s.variables[src], true
				}
			}
		}
	case 0x1a, 0x1d, 0x20, 0x28, 0x4a, 0x4b, 0x5f:
		// Early scene notifications do not own the scenario PC.
	case 0x62, 0x64, 0x65, 0x7b, 0x7c, 0x7d, 0x7e, 0x7f, 0x80, 0x81, 0x83, 0x85:
		// Independent title and credit actors. Their payloads have already
		// been consumed by the decoder, never overwrite a standing portrait.
	default:
		return fmt.Errorf("unsupported legacy GAME_SYS opcode %#02x", in.op)
	}
	return nil
}
