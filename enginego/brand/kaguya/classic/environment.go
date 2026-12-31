package classic

import (
	"errors"
	"os"
	"path/filepath"
)

// 新游戏没有活动环境文件时，按各版本的构造函数生成未解锁的初始值。
// 模板留在内存直到首次应用，浏览菜单或取消不能创建文件，更不能从
// 随盘附送的全开存档继承进度。
func initialEnvironment(id uint32) []byte {
	var b []byte
	set := func(off, value int) { le.PutUint32(b[off:], uint32(value)) }
	enable := func(indices ...int) {
		for _, i := range indices {
			set(i*4, 1)
		}
	}
	switch id {
	case 0x444:
		b = make([]byte, 0x2c0)
		enable(1, 2, 3)
		set(0x2bc, 3)
	case 0x474, 0x488:
		n := 0x2cc
		if id == 0x488 {
			n = 0x2d8
		}
		b = make([]byte, n)
		set(0, 3)
		enable(2, 3, 4, 6, 7)
	case 0x46c0a0:
		b = make([]byte, 0xc08)
		set(0, 0x458844)
		set(4, 3)
		set(48, -1000)
		set(80, -1)
		enable(2, 4, 5, 6, 8, 9, 11, 15, 16, 17, 32)
	case 0x4a43b8:
		b = make([]byte, 0x1390)
		set(0, 0x4867ec)
		set(4, 2)
		set(72, -2000)
		set(104, -1)
		set(108, 0x7fff)
		enable(2, 5, 6, 7, 8, 10, 11, 13, 17, 21, 22, 29)
	case 0x49ed18:
		b = make([]byte, 829)
		enable(0, 1, 3, 5, 7, 9, 11, 13, 17, 20, 21, 22, 23, 24, 25, 26, 27)
		set(60, 3)
		set(76, 2)
		// 829 字节版显示区从 l.wait+4=88 开始，省略两项 COLORREF：
		// 88 阴影开关（1 表示显示阴影，loadLinkDisplay 反相为 noShadow）、92 平滑、96 动画、100 特效开关（反相）、104 特效速度、108 特别画面隐藏。
		set(88, 1)
		set(92, 1)
		set(96, 1)
		set(100, 1)
		set(104, 3)
		set(108, 0)
	case 0x4cc410:
		b = make([]byte, 722)
		enable(0, 1, 3, 5, 7, 9, 11, 13, 15, 17, 19, 22, 23, 24, 25, 28, 29, 30, 31)
		set(84, 2)
		set(104, 0xffffff)
		set(108, 0xd27deb)
	case 0x42da48:
		b = make([]byte, 0x80c)
		set(0, 3)
		enable(1, 3, 4, 5, 7, 8, 10)
		set(44, -1000)
	case 0x49aa80:
		b = make([]byte, 0x1410)
		set(0, 0x47fcb0)
		set(4, 2)
		set(76, -2000)
		set(108, -1)
		set(112, 0x3ff)
		enable(2, 6, 7, 8, 9, 11, 12, 14, 18, 22, 23, 30)
	case 0x49c158, 0x4a8790, 0x4a9618:
		switch id {
		case 0x49c158:
			b = make([]byte, 0x13a0)
			set(0, 0x485398)
			set(100, 0xfff)
		case 0x4a8790:
			b = make([]byte, 0x1380)
			set(0, 0x482390)
		case 0x4a9618:
			b = make([]byte, 0x139c)
			set(0, 0x4933a8)
			set(100, 0x81f)
		}
		set(4, 2)
		set(64, -1000)
		set(96, -1)
		enable(2, 4, 5, 6, 7, 9, 10, 12, 15, 19, 20, 21)
	case 0x4e65f8, 0x4fd300, 0x51a3e0, 0x4d7b50:
		// 两个姓名按原始 CP932 字节串依次写入，长度计入两个 NUL。
		var names string
		switch id {
		case 0x4e65f8:
			b = make([]byte, 1108)
			names = "\x93\xa7\x96\xe7\x00\x8d\xb2\x91\x71\x00"
		case 0x4fd300:
			b = make([]byte, 418)
			names = "\x8c\xf5\x94\x8e\x00\x91\x90\x96\xec\x00"
		case 0x51a3e0:
			b = make([]byte, 807)
			names = "\x90\x5e\x8e\xa1\x00\x90\xce\x93\x63\x00"
		case 0x4d7b50:
			b = make([]byte, 1208)
			names = "\x88\xe8\x8d\xc6\x00\x91\x81\x90\xa3\x00"
		}
		l := linkOptions(len(b))
		enable(0, 1, 3, 5)
		set(8, -1500)
		set(16, -1000)
		for j := range l.count {
			set(28+j*l.stride, 1)
		}
		set(l.flags-4, 2)
		set(l.flags, 1)
		set(l.wait, 1)
		p := l.wait + 4
		copy(b[p:], names)
		p += len(names)
		set(p, 1)
		set(p+4, 1)
		set(p+8, 0xffffff)
		set(p+12, 0xd27deb)
		set(p+16, 1)
		set(p+20, 1)
		set(p+24, 1)
		if l.level > 0 {
			le.PutUint16(b[l.level:], 1)
		}
		if id == 0x4e65f8 {
			set(p+28, 2) // フリースクロール速度
			set(p+36, 1) // サムネイル作成（停止フラグの反転）
			set(p+40, -1) // 快存与自动存档各有独立的十槽游标。
			set(p+56, -1)
			le.PutUint16(b[kateChoiceOffset:], 0xffff)
		}
	}
	return b
}

func (s *Session) prepareEnvironment(root string) []byte {
	path := filepath.Join(root, "env.ini")
	if s.vfs != nil {
		path = filepath.Join(s.dir, "env.ini")
	}
	var id uint32
	if s.book != nil {
		id = s.book.cg
	}
	if e := s.wflSpec; e != nil && s.wflBook != nil {
		id = e.headerID()
		path = s.wflEditionPath(root, e)
		s.nativeOptions = e.options
		s.env = path
		s.length = e.size
	} else if s.vfs == nil && (s.layout.size == 0x444 || s.layout.size == 0x474 || s.layout.size == 0x488) {
		id = uint32(s.layout.size)
		s.env = path
		s.length = len(initialEnvironment(id))
		s.nativeOptions = optionLayout{unread: 32, on: [3]int{8, 16, 0}}
		if id == 0x444 {
			s.nativeOptions = optionLayout{on: [3]int{4, 12, 8}}
		}
		// ADV02 的读取器只取前 0x2cc 字节。附带环境档还包含 12 字节尾部。
		if st, err := os.Lstat(path); id == 0x474 && err == nil && st.Size() == 728 {
			s.length = 728
		}
	} else if s.vfs == nil {
		if s.book == nil || s.book.size <= 0 {
			return nil
		}
		s.nativeOptions = advOptions(id)
		if s.nativeOptions.unread == 0 {
			return nil
		}
		s.env = path
		s.length = s.book.size
	} else if s.env == "" && s.book != nil {
		s.env = path
		s.length = s.book.size
	}
	if s.env == "" {
		return nil
	}
	st, err := os.Lstat(s.env)
	if errors.Is(err, os.ErrNotExist) {
		b := initialEnvironment(id)
		if s.wflSpec != nil {
			b = s.wflSpec.initTemplate()
		}
		if len(b) == 0 {
			s.env = ""
			s.length = 0
			return nil
		}
		s.blankEnv = b
		s.length = len(b)
		if s.vfs != nil {
			s.nativeOptions = linkOptions(s.length)
		}
		return b
	}
	if err != nil || !st.Mode().IsRegular() || st.Size() != int64(s.length) {
		s.env = ""
		s.length = 0
		return nil
	}
	b, err := os.ReadFile(s.env)
	if err != nil || len(b) != s.length {
		s.env = ""
		s.length = 0
		return nil
	}
	if s.vfs != nil {
		s.nativeOptions = linkOptions(s.length)
	}
	return b
}

func (s *Session) createEnvironment(b []byte) error {
	if c := s.wflBook; c != nil && s.wflSpec != nil {
		for j, scene := range c.scenes {
			if scene.Unlocked && c.images+j*4+4 <= len(b) {
				le.PutUint32(b[c.images+j*4:], 1)
			}
		}
		for j, ok := range c.unlocked {
			if ok && c.events+j*4+4 <= len(b) {
				le.PutUint32(b[c.events+j*4:], 1)
			}
		}
		s.syncWFLGlobalsToBytes(b)
	}
	// 进入设置页之前本次会话可能已解锁 CG。合并这些记录后再绑定，
	// 以免初始全零表回读时把刚刚获得的进度清除。
	if c := s.book; c != nil {
		width := 4
		if s.vfs != nil {
			width = 1
		}
		if c.images <= 0 || (c.events <= 0 && len(c.unlocked) > 0) || c.images+len(c.scenes)*width > len(b) || c.events+len(c.unlocked)*width > len(b) {
			return bad
		}
		if c.cg == 0x46c0a0 {
			for i, v := range c.cafeGlobals {
				le.PutUint32(b[cafeGlobalsBase+i*4:], uint32(v))
			}
		}
		if c.cg == 0x49aa80 {
			for addr, v := range c.dvdGlobals {
				off := addr - dvdEnvBase
				if dvdField(addr) && off+4 <= len(b) {
					le.PutUint32(b[off:], uint32(v))
				}
			}
		}
		for off, ok := range c.railFlags {
			if ok && off >= 0 && off+4 <= len(b) {
				le.PutUint32(b[off:], 1)
			}
		}
		if c.cg == 0x42da48 {
			for j, v := range c.onnaGlobals {
				le.PutUint32(b[onnaFlags+j*4:], uint32(v))
			}
		}
		if base := c.endingBase(); base != 0 {
			for j, flag := range c.endings {
				le.PutUint32(b[base+j*4:], uint32(flag))
			}
		}
		c.mergeLinkProgress(b)
		for j, scene := range c.scenes {
			if scene.Unlocked {
				b[c.images+j*width] = 1
			}
		}
		for j, ok := range c.unlocked {
			if ok {
				b[c.events+j*width] = 1
			}
		}
	}
	if err := os.MkdirAll(filepath.Dir(s.env), 0755); err != nil {
		return err
	}
	// O_EXCL 防止菜单打开后由另一会话生成的进度被初始模板覆盖。
	f, err := os.OpenFile(s.env, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(s.env)
		return err
	}
	s.blankEnv = nil
	if c := s.wflBook; c != nil {
		c.unsaved, c.linkDirty = false, false
		c.size = len(b)
		c.bind(s.env, 4)
		s.syncWFLFinishedScenes()
	}
	if s.book != nil {
		s.book.unsaved, s.book.linkDirty = false, false
		if s.vfs != nil {
			s.book.size = len(b)
			s.book.bind(s.env, 1)
		} else {
			s.book.bind(s.env, 4)
		}
	}
	return nil
}
