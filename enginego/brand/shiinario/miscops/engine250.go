package miscops

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"io"

	"kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/brand/shiinario/vm"
)

// registerEngine250 ports ScnVm.Engine250.cpp's plain registrations for the
// v2.50 executable. 0113 already exists in fileops and 009C's glyph is owned
// by the text family, so neither is touched here.
func (s *state) registerEngine250() {
	// 1072 dst, frame, x, y, w, h, src, frame, sx, sy, rx, ry: a box blur
	// of a picture rectangle into another (FUN_0041F440).
	s.add(0x1072, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 12)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		return finish(s.boxBlur250(m, args))
	})

	// 0410 v: v = RIO.INI's GetKeyboardState (0 when DirectInput reads the
	// keys as scan codes). The native handler stores 0 unconditionally.
	s.add(0x0410, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		return finish(store(m, task, instruction, 0, 0))
	})

	// 077A w, h: the window size the v2.50 START sets at start. Kept in
	// state; no opcode reads it back through miscops.
	s.add(0x077A, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 2)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		s.size250 = [2]int32{args[0], args[1]}
		return runtime.StatusOK, nil
	})

	// 02FD data, size, level, block, blockSize: data packed with zlib at
	// level into a new block [total size, size, stream] (FUN_00421F90).
	s.add(0x02FD, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 3)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		data, size, level := args[0], args[1], args[2]
		if size < 0 || level < -1 || level > 9 {
			return scriptErrorf("miscops: 02FD size %d level %d", size, level)
		}
		source, err := m.ReadBytes(uint32(data), size)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		var buf bytes.Buffer
		writer, err := zlib.NewWriterLevel(&buf, int(level))
		if err != nil {
			return runtime.StatusScriptError, err
		}
		if _, err := writer.Write(source); err != nil {
			return runtime.StatusScriptError, err
		}
		if err := writer.Close(); err != nil {
			return runtime.StatusScriptError, err
		}
		packed := buf.Bytes()
		out := make([]byte, 8+len(packed))
		binary.LittleEndian.PutUint32(out[0:], uint32(len(out)))
		binary.LittleEndian.PutUint32(out[4:], uint32(size))
		copy(out[8:], packed)
		// The engine's block is as large as zlib's bound; what follows the
		// stream is unused.
		blockBytes := len(out)
		if want := (int(size)+32)/8 + int(size) + 256; want > blockBytes {
			blockBytes = want
		}
		if int64(blockBytes) > 1<<31-1 {
			return scriptErrorf("miscops: 02FD block of %d bytes", blockBytes)
		}
		block, err := m.Allocate(int32(blockBytes))
		if err != nil {
			return runtime.StatusScriptError, err
		}
		if err := m.WriteBytes(block, out); err != nil {
			return runtime.StatusScriptError, err
		}
		if err := store(m, task, instruction, 3, int32(block)); err != nil {
			return runtime.StatusScriptError, err
		}
		return finish(store(m, task, instruction, 4, int32(len(out))))
	})

	// 02FE block, data, size: a block of 02FD unpacked into a new one of
	// the size it names (FUN_00422030).
	s.add(0x02FE, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		args, err := values(m, task, instruction, 1)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		block := uint32(args[0])
		totalU, err := m.ReadU32(block)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		sizeU, err := m.ReadU32(vm.Add32(block, 4))
		if err != nil {
			return runtime.StatusScriptError, err
		}
		total, size := int32(totalU), int32(sizeU)
		if size < 0 || total < 8 {
			return scriptErrorf("miscops: 02FE total %d size %d", total, size)
		}
		var output []byte
		if size > 0 {
			input, err := m.ReadBytes(vm.Add32(block, 8), total-8)
			if err != nil {
				return runtime.StatusScriptError, err
			}
			reader, err := zlib.NewReader(bytes.NewReader(input))
			if err != nil {
				return scriptErrorf("miscops: 02FE zlib stream: %v", err)
			}
			output, err = io.ReadAll(reader)
			_ = reader.Close()
			if err != nil || len(output) != int(size) {
				return scriptErrorf("miscops: 02FE unpacks to %d bytes, want %d", len(output), size)
			}
		}
		alloc := size
		if alloc < 1 {
			alloc = 1
		}
		data, err := m.Allocate(alloc)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		if len(output) > 0 {
			if err := m.WriteBytes(data, output); err != nil {
				return runtime.StatusScriptError, err
			}
		}
		if err := store(m, task, instruction, 1, int32(data)); err != nil {
			return runtime.StatusScriptError, err
		}
		return finish(store(m, task, instruction, 2, size))
	})
}

// boxBlur250 is FUN_0041F440 exactly: a box blur of the source rectangle at
// (sx, sy) into the destination rectangle (x, y, w, h), clipped to the
// destination frame, rx pixels wide along rows and ry high down columns (at
// least 1). The rows go through a scratch frame the source frame's size, the
// columns from it into the destination; the edges repeat the rectangle's
// first pixel and the pixel 4 before its end, and four bytes are a pixel
// whatever the frames have. A window sum becomes
// ((0xFFFFFFFF / n) * sum + 0x10000) >> 32 per channel.
func (s *state) boxBlur250(m *runtime.Machine, a []int32) error {
	dstSlot, dstFrame, x, y, w, h := a[0], a[1], a[2], a[3], a[4], a[5]
	srcSlot, srcFrame, sx, sy, rx, ry := a[6], a[7], a[8], a[9], a[10], a[11]
	dstPicture, err := m.Picture(int(dstSlot))
	if err != nil {
		return err
	}
	srcPicture, err := m.Picture(int(srcSlot))
	if err != nil {
		return err
	}
	if dstPicture == 0 || srcPicture == 0 {
		return nil
	}
	frameOf := func(picture uint32, frame int32) (uint32, error) {
		count, err := m.ReadU32(vm.Add32(picture, 4))
		if err != nil {
			return 0, err
		}
		if uint32(frame) > count {
			return 0, nil
		}
		return m.ReadU32(vm.Add32(picture, 8+4*uint32(frame)))
	}
	df, err := frameOf(dstPicture, dstFrame)
	if err != nil {
		return err
	}
	sf, err := frameOf(srcPicture, srcFrame)
	if err != nil {
		return err
	}
	if df == 0 || sf == 0 {
		return nil
	}
	d := [4]int32{x, y, x + w, y + h}
	sc := [4]int32{sx, sy, sx + w, sy + h}
	dstW, err := m.ReadU32(df)
	if err != nil {
		return err
	}
	dstH, err := m.ReadU32(vm.Add32(df, 4))
	if err != nil {
		return err
	}
	if !clipRect(&d, &sc, int32(dstW), int32(dstH)) {
		return nil
	}
	width, height := d[2]-d[0], d[3]-d[1]
	if width <= 0 || height <= 0 {
		return nil
	}
	stride := func(f uint32) (int32, error) {
		fw, err := m.ReadU32(f)
		if err != nil {
			return 0, err
		}
		rowPtr, err := m.ReadU32(vm.Add32(f, 0x14))
		if err != nil {
			return 0, err
		}
		code, err := m.ReadI32(rowPtr)
		if err != nil {
			return 0, err
		}
		bpp := int32(3)
		if code < 0 {
			bpp = 4
		}
		return int32(fw)*bpp + 8, nil
	}
	dstStride, err := stride(df)
	if err != nil {
		return err
	}
	srcStride, err := stride(sf)
	if err != nil {
		return err
	}
	dstRow, err := m.ReadU32(vm.Add32(df, 0x14))
	if err != nil {
		return err
	}
	srcRow, err := m.ReadU32(vm.Add32(sf, 0x14))
	if err != nil {
		return err
	}
	dstBase := vm.Add32(dstRow, 8)
	srcBase := vm.Add32(srcRow, 8)
	srcH, err := m.ReadU32(vm.Add32(sf, 4))
	if err != nil {
		return err
	}
	bufferBytes := int32(srcH) * srcStride
	if rx < 1 {
		rx = 1
	}
	if ry < 1 {
		ry = 1
	}
	if int64(rx)+int64(width) > 1<<24 || int64(ry)+int64(height) > 1<<24 {
		return fmt.Errorf("miscops: 1072 blur window %dx%d is absurd", rx, ry)
	}
	left, top := sc[0], sc[1]
	right, bottom := left+width, top+height
	edges := make([]int32, max(rx+width, ry+height))

	// A window's four sums written as a pixel, then the leaving pixel out
	// and the entering one in — read one rectangle edge further on, as the
	// executable does after the first sum.
	line := func(first, cursor, to uint32, toStep, count, window int32) error {
		scale := uint32(0xFFFFFFFF) / uint32(window)
		var b0, b1, b2, b3 uint32
		for k := int32(0); k < window; k++ {
			p, err := m.ReadU32(vm.Add32(first, uint32(edges[k])))
			if err != nil {
				return err
			}
			b0 += p & 0xFF
			b1 += (p >> 8) & 0xFF
			b2 += (p >> 16) & 0xFF
			b3 += p >> 24
		}
		channel := func(sum uint32) uint32 {
			return uint32((uint64(scale)*uint64(sum) + 0x10000) >> 32)
		}
		for k := int32(0); k < count; k++ {
			pixel := (channel(b0) & 0xFF) | (channel(b1)&0xFF)<<8 | (channel(b2)&0xFF)<<16 | channel(b3)<<24
			if err := m.WriteU32(to, pixel); err != nil {
				return err
			}
			to = vm.Add32(to, uint32(toStep))
			leaving, err := m.ReadU32(vm.Add32(cursor, uint32(edges[k])))
			if err != nil {
				return err
			}
			entering, err := m.ReadU32(vm.Add32(cursor, uint32(edges[k+window])))
			if err != nil {
				return err
			}
			b0 = b0 - (leaving & 0xFF) + (entering & 0xFF)
			b1 = b1 - ((leaving >> 8) & 0xFF) + ((entering >> 8) & 0xFF)
			b2 = b2 - ((leaving >> 16) & 0xFF) + ((entering >> 16) & 0xFF)
			b3 = b3 - (leaving>>24) + (entering >> 24)
		}
		return nil
	}

	// Along the rows: byte offsets of the window's pixels, edges repeated.
	for k, at := int32(0), left-rx/2; k < rx+width; k, at = k+1, at+1 {
		switch {
		case at < left:
			edges[k] = left * 4
		case at >= right:
			edges[k] = right*4 - 16
		default:
			edges[k] = at * 4
		}
	}
	if ry == 1 {
		// Rows only: straight from the source into the destination.
		for row := int32(0); row < height; row++ {
			srcLine := vm.Add32(srcBase, uint32(top+row)*uint32(srcStride))
			dstLine := vm.Add32(vm.Add32(dstBase, uint32(d[1]+row)*uint32(dstStride)), uint32(d[0])*4)
			if err := line(srcLine, vm.Add32(srcLine, uint32(left)*4), dstLine, 4, width, rx); err != nil {
				return err
			}
		}
		return nil
	}
	if bufferBytes <= 0 {
		return nil
	}
	buffer, err := m.Allocate(bufferBytes)
	if err != nil {
		return err
	}
	defer m.Free(buffer)
	if rx == 1 {
		data, err := m.ReadBytes(srcBase, bufferBytes)
		if err != nil {
			return err
		}
		if err := m.WriteBytes(buffer, data); err != nil {
			return err
		}
	} else {
		for row := top; row < bottom; row++ {
			srcLine := vm.Add32(srcBase, uint32(row)*uint32(srcStride))
			bufLine := vm.Add32(vm.Add32(buffer, uint32(row)*uint32(srcStride)), uint32(left)*4)
			if err := line(srcLine, vm.Add32(srcLine, uint32(left)*4), bufLine, 4, width, rx); err != nil {
				return err
			}
		}
	}
	// Down the columns, from the buffer.
	for k, at := int32(0), top-ry/2; k < ry+height; k, at = k+1, at+1 {
		switch {
		case at < top:
			edges[k] = top * srcStride
		case at >= bottom:
			edges[k] = (bottom - 4) * srcStride
		default:
			edges[k] = at * srcStride
		}
	}
	for column := int32(0); column < width; column++ {
		bufCol := vm.Add32(buffer, uint32(left+column)*4)
		dstCol := vm.Add32(vm.Add32(dstBase, uint32(d[1])*uint32(dstStride)), uint32(d[0]+column)*4)
		if err := line(bufCol, vm.Add32(buffer, uint32(top)*uint32(srcStride)+uint32(left+column)*4), dstCol, dstStride, height, ry); err != nil {
			return err
		}
	}
	return nil
}

// clipRect is FUN_00417790: r (left, top, right, bottom) clipped to
// (0, 0, width, height); false when nothing is left. A following rectangle
// moves its left/top with r's and its right/bottom by r's.
func clipRect(r, follow *[4]int32, width, height int32) bool {
	if r[0] > width || r[1] > height {
		return false
	}
	if r[0] < 0 {
		if r[2] <= 0 {
			return false
		}
		if follow != nil {
			follow[0] -= r[0]
			follow[2] -= r[2]
		}
		r[0] = 0
	}
	if r[1] < 0 {
		if r[3] <= 0 {
			return false
		}
		if follow != nil {
			follow[1] -= r[1]
			follow[3] -= r[3]
		}
		r[1] = 0
	}
	if r[2] > width {
		r[2] = width
	}
	if r[3] > height {
		r[3] = height
	}
	return true
}
