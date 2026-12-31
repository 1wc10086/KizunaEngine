package format

import "sort"

type anmCommand struct {
	kind byte
	a, b int
}

type anmKey struct {
	tick  int64
	frame int
}

type anmTrack struct {
	keys []anmKey
}

// Frame 命令更新一个独立图层，Wait 命令推进共用时钟。只保存发生变化
// 的图层，避免把每个瞬间展开成所有图层的完整副本。
func (a *ANM) setCommandTimeline(commands []anmCommand, loop bool) {
	var tick int64
	tracks := make(map[int][]anmKey)
	for _, command := range commands {
		switch command.kind {
		case 1:
			layer, frame := command.a, command.b
			if layer < 0 || layer >= 256 || frame < -1 || frame >= len(a.Frames) {
				continue
			}
			keys := tracks[layer]
			if last := len(keys) - 1; last >= 0 {
				if keys[last].tick == tick {
					// 同一时刻的多次写入只有最后一次可见。恢复原帧时
					// 删除临时关键帧，避免让宿主重复合成相同画面。
					if last > 0 && keys[last-1].frame == frame {
						tracks[layer] = keys[:last]
					} else {
						keys[last].frame = frame
					}
					continue
				}
				if keys[last].frame == frame {
					continue
				}
			}
			tracks[layer] = append(keys, anmKey{tick: tick, frame: frame})
		case 2:
			tick += int64(min(max(command.a, 1), 65535))
		}
	}
	if len(tracks) == 0 {
		return
	}
	a.duration = max(tick, 1)
	a.Loop = loop
	for layer := range 256 {
		if keys := tracks[layer]; len(keys) != 0 {
			a.tracks = append(a.tracks, anmTrack{keys: keys})
		}
	}
}

// VisitFrames 按图层顺序发出当前可见帧，并返回下一次可能改变的绝对
// tick。没有后续变化时返回 0。帧和时间轴随资源缓存复用。
func (a *ANM) VisitFrames(tick int64, visit func(*Image)) int64 {
	if len(a.tracks) == 0 {
		if len(a.Frames) != 0 {
			visit(a.Frames[0])
		}
		return 0
	}
	tick = max(tick, 0)
	var cycle int64
	if a.Loop {
		cycle = tick / a.duration * a.duration
		tick -= cycle
	}
	var next int64
	for _, track := range a.tracks {
		keys := track.keys
		index := sort.Search(len(keys), func(i int) bool { return keys[i].tick > tick })
		frame := -1
		if index > 0 {
			frame = keys[index-1].frame
		}
		if frame >= 0 {
			visit(a.Frames[frame])
		}
		var candidate int64
		if index < len(keys) && (!a.Loop || keys[index].tick < a.duration) {
			candidate = cycle + keys[index].tick
		} else if a.Loop {
			// A → B → A has no change at the loop boundary. Schedule B
			// in the next cycle directly, or a retained frame stalls at A.
			start := cycle + a.duration
			// 循环开始时图层默认隐藏，直到首条显示指令。
			// 末帧也隐藏时仍需查找下一轮的首次显示。
			if keys[0].tick > 0 && frame >= 0 {
				candidate = start // The layer is hidden until its first cue.
			} else {
				for _, key := range keys {
					if key.tick >= a.duration {
						break
					}
					if key.frame != frame {
						candidate = start + key.tick
						break
					}
				}
			}
		}
		if candidate != 0 && (next == 0 || candidate < next) {
			next = candidate
		}
	}
	return next
}

// BindAN20 joins a command-only AN20 with its external PL00/PL10 frames.
// Several timings can reference one plate. Keep tracks private to each
// timeline so switching variants never changes a running story animation.
func BindAN20(data []byte, plate *ANM) (*ANM, error) {
	if len(data) < 8 || string(data[:4]) != "AN20" || plate == nil || len(plate.Frames) == 0 {
		return nil, anmErrHeader
	}
	r := &anmReader{data: data}
	var commands []anmCommand
	if err := anmReadTable(r, &commands); err != nil {
		return nil, err
	}
	anim := &ANM{Frames: plate.Frames}
	anim.setCommandTimeline(commands, data[6] != 0)
	if len(anim.tracks) == 0 {
		return nil, anmErrHeader
	}
	return anim, nil
}
