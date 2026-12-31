// 已移植的辅助字形布局与运动状态的运行时入口。
package session

import (
	"fmt"

	"kizuna/enginego/core"
)

func (s *Session) auxiliaryHost() *auxTextHost2 {
	s.auxiliary.SceneObjectAt = func(id int32) *sceneObject {
		return s.scene.Object(uint32(id))
	}
	return &s.auxiliary
}

func (s *Session) auxiliaryCommand(c *callCtx) (bool, error) {
	host := s.auxiliaryHost()
	if c.cmd == 0x383 || c.cmd == 0x39d {
		return host.handleAuxiliaryScene(c)
	}
	if c.cmd == 0x39c || c.cmd == 0x39f {
		return host.handleAuxiliaryMotion(c)
	}
	slot, err := c.arg(1)
	if err != nil {
		return false, err
	}
	if slot >= auxiliaryTexts {
		return false, fmt.Errorf("cmvs: auxiliary slot outside 0..7")
	}
	if c.cmd == 0x380 {
		args, err := c.args(4)
		if err != nil {
			return false, err
		}
		face, err := c.m.ResolveString(args[1])
		if err != nil {
			return false, err
		}
		group, err := newAuxText2(args[2], args[3], [2]uint32{uint32(s.screenW), uint32(s.screenH)})
		if err != nil {
			return false, err
		}
		if len(face) != 0 {
			group.face = append([]byte(nil), face...)
		}
		if _, err := c.finish(4); err != nil {
			return false, err
		}
		host.Texts[slot] = group
		c.set0(1)
		return false, nil
	}
	if c.cmd == 0x382 {
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		host.Texts[slot] = nil
		return false, nil
	}
	group, err := host.group(slot)
	if err != nil {
		return false, err
	}
	switch c.cmd {
	case 0x38b, 0x390:
		value, err := c.argS(2)
		if err != nil {
			return false, err
		}
		encoding := fontCellEncodingOf(detectEnc(value))
		if c.cmd == 0x38b {
			layout, err := group.layout(encoding, value)
			if err != nil {
				return false, err
			}
			if _, err := c.finish(2); err != nil {
				return false, err
			}
			group.appendLayout(layout)
		} else {
			widths, err := group.measure(encoding, value)
			if err != nil {
				return false, err
			}
			if _, err := c.finish(2); err != nil {
				return false, err
			}
			c.set0(widths[0])
			c.setResult(1, widths[1])
			c.setResult(4, widths[2])
		}
		return false, nil
	case 0x397:
		name, err := c.argS(2)
		if err != nil {
			return false, err
		}
		img, found, err := s.loadImage(name)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		if found {
			group.secondaryImage = img
		}
		return false, nil
	}
	count := 1
	switch c.cmd {
	case 0x385, 0x396, 0x39a:
		count = 5
	case 0x387:
		count = 4
	case 0x389, 0x38c, 0x39e:
		count = 3
	case 0x38e, 0x38f, 0x392, 0x393:
		count = 2
	case 0x386, 0x398, 0x39b, 0x3a0:
	default:
		return false, fmt.Errorf("cmvs: unregistered auxiliary command 0x%x", c.cmd)
	}
	a, err := c.args(count)
	if err != nil {
		return false, err
	}
	if _, err := c.finish(count); err != nil {
		return false, err
	}
	switch c.cmd {
	case 0x385:
		group.setLayout([4]uint32{a[1], a[2], a[3], a[4]})
	case 0x386:
		group.clearContent()
	case 0x387:
		group.setTextParameters(a[1], a[2], a[3])
	case 0x389:
		group.setColors(a[1], a[2])
	case 0x38c:
		group.setCursor(a[1], a[2])
	case 0x38e:
		group.setField148(a[1])
	case 0x38f:
		group.setLayer(a[1])
	case 0x392:
		group.setField140(a[1])
	case 0x393:
		group.setField144(a[1])
	case 0x396:
		group.setBounds([4]uint32{a[1], a[2], a[3], a[4]})
	case 0x398, 0x39e:
		position := group.position()
		if c.cmd == 0x39e {
			position = group.clampPosition(a[1], a[2])
		}
		c.setResult(1, position[0])
		c.setResult(2, position[1])
	case 0x39a:
		group.setPositionBounds([4]uint32{a[1], a[2], a[3], a[4]})
	case 0x39b:
		c.set0b(group.word(368) != 0)
	case 0x3a0:
		group.stopMotion()
	}
	return false, nil
}

func (s *Session) auxiliaryTextRuns() []core.TextRun {
	var runs []core.TextRun
	for _, group := range s.auxiliary.Texts {
		if group == nil {
			continue
		}
		position := group.position()
		for i, glyph := range group.glyphs {
			size := int32(glyph.size)
			if size <= 0 {
				continue
			}
			text := decodeText(msgCodeBytes(encCP932, glyph.code))
			runs = append(runs, core.TextRun{
				Text: text, X: int32(position[0]) + glyph.position[0],
				Y:    int32(position[1]) + glyph.position[1] + int32(float64(size)*0.85),
				Size: size, Color: 0xff000000 | glyph.colors[0]&0xffffff,
				Outline: 0xff000000 | glyph.colors[1]&0xffffff,
				Alpha:   1, HasAlpha: true, Order: int32(glyph.layer), Layer: int32(glyph.layer), Seq: int32(i + 1),
			})
		}
	}
	return runs
}
