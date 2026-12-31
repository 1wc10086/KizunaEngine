// 对应 Rust 的 runtime 系统存档宿主。格式解析、持久区映射和原子备份复用 format。
package session

import (
	"errors"
	"os"
	"path/filepath"

	"kizuna/enginego/brand/cmvs/format"
	"kizuna/enginego/brand/cmvs/vm"
)

func (s *Session) persistentStarts() format.PersistentStarts {
	starts := format.DefaultPersistentStarts()
	if value, ok := s.bootSettings[0x2000+vm.CmdPersistentBitStart]; ok {
		starts.Bit = value
	}
	if value, ok := s.bootSettings[0x2000+vm.CmdPersistentIntStart]; ok {
		starts.Integer = value
	}
	if value, ok := s.bootSettings[0x2000+vm.CmdPersistentStrStart]; ok {
		starts.String = value
	}
	return starts
}

func (s *Session) systemSaveSource() (format.SystemSaveSource, error) {
	name := format.SystemSaveFileName(s.family)
	path := filepath.Join(s.root, "savedata", name)
	// 备份存在而主档缺失时，避免把旧模板误当成当前进度。
	backup := filepath.Join(filepath.Dir(path), name[:len(name)-4]+".bak")
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return format.NewFileSystemSaveForProfile(s.family, path), nil
	}
	if _, err := os.Lstat(backup); !errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("cmvs: system save is missing while its backup exists")
	}
	if s.family == format.SaveFamilyCVNS {
		if _, registered := s.bootPaths[slotKey{strSaveDir, 0}]; registered {
			path = filepath.Join(s.saveDirPath(), name)
			return format.NewFileSystemSaveForProfile(s.family, path), nil
		}
	}
	return format.NewFileSystemSaveForProfile(s.family, filepath.Join(s.root, "save", name)), nil
}

func (s *Session) systemSaveID() *uint32 {
	if s.gameID == 0 {
		return nil
	}
	return &s.gameID
}

func (s *Session) cmdSystemRead(c *callCtx) (bool, error) {
	// 0x2128 与 CVNS 0x21c0 均无参数。候选表先通过校验，再提交到各机器共享的 State。
	candidate := c.m.State.Clone()
	host := *s.systemSave
	source, err := s.systemSaveSource()
	if err != nil {
		return false, err
	}
	if c.cmd == 0x5c0 {
		_, err = host.HandleCSS0Read(source, candidate, s.persistentStarts())
	} else {
		_, err = host.HandleRead(source, candidate, s.systemSaveID())
	}
	if err != nil {
		return false, err
	}
	if _, err := c.finish(0); err != nil {
		return false, err
	}
	*c.m.State = *candidate
	*s.systemSave = host
	s.systemSaveReady = true
	return false, nil
}

func (s *Session) cmdSystemWrite(c *callCtx) (bool, error) {
	if err := s.writeSystemSave(); err != nil {
		return false, err
	}
	s.systemSaveReady = true
	return c.finish(0)
}

func (s *Session) writeSystemSave() error {
	if s.state == nil || s.systemSave == nil {
		return errNotOpen
	}
	if s.family == format.SaveFamilyCMVS && s.systemSaveID() == nil {
		return nil
	}
	if s.systemOutput == nil {
		// 使用上游的独立 savedata 目录，Windows 版原有的 save/system.dat 只作读入模板。
		output, err := format.OpenProfileSystemSaveGameSavedata(s.root)
		if err != nil {
			return err
		}
		s.systemOutput = output
	}
	if s.family == format.SaveFamilyCVNS {
		starts, err := s.persistentStarts().Checked()
		if err != nil {
			return err
		}
		if err := s.systemOutput.SetCSS0(&starts); err != nil {
			return err
		}
		s.systemSave.SetCSS0(starts)
	}
	random := format.NewCrtRandom(s.randState)
	if err := s.systemSave.WriteNow(s.state, s.systemOutput, random, s.systemSaveID()); err != nil {
		return err
	}
	s.randState = random.State()
	return nil
}
