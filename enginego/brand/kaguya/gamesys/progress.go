package gamesys

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"kizuna/enginego/brand/kaguya/format"
)

type eventGroup struct {
	Name string
	Slots []eventSlot
}

type eventSlot struct {
	Name string
	Events []eventEntry
}

type eventEntry struct {
	Name string
	Unlocked bool
	offset int
}

// e_value.tbl and g_value.tbl belong to the installation, not the slot.
// Loading an older save must not revoke a gallery or an ending.
type nativeProgress struct {
	product string
	names []string
	choiceFields map[int32]int
	global [2000]int32
	scripts []scriptFlag
	cg, replay []eventGroup
	eventData []byte
	byImage, byScene map[string][]*eventEntry
	globalDirty, eventDirty bool
}

func readBounded(path string, limit int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > int64(limit) {
		return nil, errNativeData
	}
	data := make([]byte, int(info.Size()))
	_, err = io.ReadFull(f, data)
	return data, err
}

func readTable(data []byte) (*nativeStream, error) {
	if len(data) < 5 {
		return nil, errNativeData
	}
	xorBytes(data[1:], data[0])
	return &nativeStream{data: data[1:]}, nil
}

func (p *nativeProgress) parseEvents(data []byte) error {
	b, err := readTable(data)
	if err != nil {
		return err
	}
	// 2010 年的三套表在解锁标记后直接保存文件名。多读一个 DWORD
	// 仍能找到字符串末尾，却会截掉名字前四字节，导致查图和解锁都失效。
	imageStride := 9
	switch p.product {
	case "old-kiriya", "old-splash", "old-train":
		imageStride = 5
	}
	p.eventData = b.data
	p.byImage = make(map[string][]*eventEntry)
	p.byScene = make(map[string][]*eventEntry)
	// Store the original record offsets, including unknown/reserved values.
	// Updating a flag must not re-encode unrelated CP932 names or aliases.
	for section := range 2 {
		index := p.byImage
		if section == 1 {
			index = p.byScene
		}
		groups := make([]eventGroup, b.count(0, 256, 5))
		for i := range groups {
			group := &groups[i]
			b.str(&group.Name)
			group.Slots = make([]eventSlot, b.count(0, 4096, 5))
			for j := range group.Slots {
				slot := &group.Slots[j]
				n := 1
				if section == 0 {
					b.str(&slot.Name)
					n = b.count(0, 4096, imageStride)
				}
				slot.Events = make([]eventEntry, n)
				for k := range slot.Events {
					e := &slot.Events[k]
					e.offset = b.pos
					var flag, reserved int32
					b.number(&flag)
					e.Unlocked = flag != 0
					if section == 1 {
						b.str(&slot.Name)
					} else if imageStride == 9 {
						b.number(&reserved)
					}
					b.str(&e.Name)
					if b.err != nil {
						return b.err
					}
					key := strings.ToLower(e.Name)
					index[key] = append(index[key], e)
				}
			}
		}
		if section == 0 {
			p.cg = groups
		} else {
			p.replay = groups
		}
	}
	return b.finish()
}

func (s *Session) loadProgress() error {
	p := &s.progress
	archive := s.archives["scr"]
	raw, err := archive.Read("value.tbl")
	if err != nil {
		return err
	}
	for _, line := range bytes.Split(raw, []byte("\r\n")) {
		if len(line) != 0 {
			p.names = append(p.names, format.GameSysString(line))
		}
	}
	// Route variable IDs index the fixed LocalData bank, including
	// when rebuilding a map preview without running its script.
	if len(p.names) > len(p.global) {
		return fmt.Errorf("value.tbl: %w", errNativeData)
	}
	p.product = legacyEdition(archive)
	// Product IDs are the InternalName version resources in GAME_SYS.EXE.
	// Match on the installed script schema so EXE-less copies also work.
	for _, name := range p.names {
		switch name {
		case "sha_seq":
			p.product = "KA-0120"
		case "lux_seq":
			p.product = "KA-0115"
		case "mok_seq":
			p.product = "KA-0125"
		case "rub_seq":
			p.product = "KA-0131"
		case "tow_seq":
			p.product = "KA-0128"
		}
	}
	if p.product == "" {
		// Several early releases retain unused *_seq names from earlier
		// scripts. The first sequence in the bank identifies the active set.
		for _, name := range p.names {
			switch name {
			case "nam_seq":
				p.product = "KA-065"
			case "sio_seq":
				p.product = "KA-0071"
			case "mik_tokkun_seq":
				p.product = "KA-0073"
			case "kag_seq":
				p.product = "KA-0075"
			case "iri_seq":
				p.product = "KA-0079"
			case "hon_seq":
				p.product = "KA-0081"
			case "kyo_seq":
				p.product = "KA-0083"
			case "mom_seq":
				p.product = "KA-0085"
			case "rin_seq":
				p.product = "KA-0087"
			case "iro_seq":
				p.product = "KA-0098"
			case "sak_seq":
				p.product = "KA-0101"
			case "sat_seq":
				p.product = "KA-0111"
			case "min_seq":
				p.product = "KA-0102"
			case "har_seq":
				p.product = "KA-0099"
			case "kya_seq":
				p.product = "KA-0089"
			case "kok_seq":
				p.product = "KA-0095"
			case "mit_seq":
				p.product = "KA-0093"
			}
			if p.product != "" {
				break
			}
		}
	}
	// The operand of a flagged choice is a globalvalue.tbl row, not
	// the result variable. Its order varies and zero is a valid row.
	if compactLayout(p.product) != 0 {
		raw, err := archive.Read("globalvalue.tbl")
		if err != nil {
			return err
		}
		p.choiceFields = make(map[int32]int, 2)
		for i, line := range bytes.Split(raw, []byte("\r\n")) {
			switch format.GameSysString(line) {
			case "%auto_semen_vagina":
				p.choiceFields[int32(i)] = 0x4c
			case "%auto_semen_face":
				p.choiceFields[int32(i)] = 0x50
			}
		}
	}
	for _, name := range archive.Names() {
		if stem, ok := strings.CutSuffix(name, ".scr"); ok {
			p.scripts = append(p.scripts, scriptFlag{name: stem})
		}
	}
	raw, err = readBounded(filepath.Join(s.saveDir, "g_value.tbl"), 2<<20)
	if err == nil {
		b, err := readTable(raw)
		if err != nil {
			return err
		}
		b.words(p.global[:])
		var flags []scriptFlag
		b.scripts(&flags)
		if err := b.finish(); err != nil {
			return fmt.Errorf("g_value.tbl: %w", err)
		}
		p.scripts = flags
	} else if !os.IsNotExist(err) {
		return err
	}
	s.resetScenarios()
	raw, err = readBounded(filepath.Join(s.saveDir, "e_value.tbl"), 2<<20)
	if os.IsNotExist(err) {
		raw, err = archive.Read("eventfg.tbl")
	}
	if err != nil {
		return err
	}
	if err := p.parseEvents(raw); err != nil {
		return fmt.Errorf("e_value.tbl: %w", err)
	}
	raw, err = readBounded(filepath.Join(s.saveDir, "readfg.idx"), len(s.strings))
	if err == nil {
		if len(raw) != len(s.flags) {
			return fmt.Errorf("readfg.idx: %w", errNativeData)
		}
		copy(s.flags, raw)
	} else if !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (s *Session) resetScenarios() {
	s.scenarios = make([]scriptFlag, len(s.progress.scripts))
	for i, flag := range s.progress.scripts {
		s.scenarios[i].name = flag.name
	}
}

func (s *Session) markScript(name string) {
	if s.menu.replaying {
		return
	}
	stem := strings.TrimSuffix(name, ".scr")
	for i, flag := range s.scenarios {
		if strings.EqualFold(flag.name, stem) {
			s.scenarios[i].value = 1
			break
		}
	}
	for i, flag := range s.progress.scripts {
		if strings.EqualFold(flag.name, stem) && flag.value == 0 {
			s.progress.scripts[i].value = 1
			s.progress.globalDirty = true
			break
		}
	}
}

func (p *nativeProgress) unlock(entries []*eventEntry) {
	for _, e := range entries {
		if !e.Unlocked {
			e.Unlocked, p.eventDirty = true, true
			binary.LittleEndian.PutUint32(p.eventData[e.offset:], 1)
		}
	}
}

func (s *Session) Checkpoint() error {
	if s.saveDir == "" || !s.ready {
		return nil
	}
	var result error
	write := func(name string, data []byte, dirty *bool) {
		if err := writeAtomic(filepath.Join(s.saveDir, name), data); err != nil {
			result = errors.Join(result, err)
		} else {
			*dirty = false
		}
	}
	if s.flagsDirty {
		write("readfg.idx", s.flags, &s.flagsDirty)
	}
	if s.logDirty {
		log := s.messageLog
		if isLegacyBoard(s.progress.product) {
			log = legacyLog(log)
		}
		write("msg.log", log, &s.logDirty)
	}
	p := &s.progress
	if p.globalDirty {
		b := nativeStream{writing: true}
		b.words(p.global[:])
		b.scripts(&p.scripts)
		if err := b.finish(); err != nil {
			result = errors.Join(result, err)
		} else {
			write("g_value.tbl", fileEnvelope(b.data), &p.globalDirty)
		}
	}
	if p.eventDirty {
		write("e_value.tbl", fileEnvelope(p.eventData), &p.eventDirty)
	}
	return errors.Join(result, s.saveEnvironment())
}
