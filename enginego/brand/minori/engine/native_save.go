package engine

// 本文件负责与 Minori 原版存档（edenNNNN.sav）互操作。
//
// 宿主自己的槽位仍然用 Snapshot（KZMINORI1 魔数）保存完整的 Go VM 状态；
// 原版存档只是“变量表 + backlog”的文本正文，因此这里把 vm.SaveData 与舞台
// 附加键合并后交给 format.WriteSav / WritePortSav。这样既可以让本移植读入
// 原版存档，也可以让原版（或汉化补丁）读回我们写出的文件。

import (
	"errors"
	"strconv"

	"kizuna/enginego/brand/minori/format"
	"kizuna/enginego/brand/minori/stage"
	"kizuna/enginego/brand/minori/vm"
)

// NativeSave 是一份原版存档：容器头（注释与 route）、正文和脚本名。
type NativeSave struct {
	Header format.SaveHeader
	Data   *format.SaveData
	Script string
}

// EncodeNativeSave 按原版容器（CP932 注释与正文）编码。
//
// 调用方若有汉化覆盖，可改用 EncodeNativeSaveWithPort(..., true)；本函数
// 不接触 VFS，保持为纯字节转换。
func EncodeNativeSave(vm *vm.Vm[*Host], scene *stage.Scene, comment string) ([]byte, error) {
	return EncodeNativeSaveWithPort(vm, scene, comment, false)
}

// EncodeNativeSaveWithPort 是带容器选择的编码入口。
//
// port 为 true 时用 UTF-8 的端口容器（WritePortSav），否则用原版 CP932 容器
// （WriteSav）。CP932 无法表示的字符由 format.StringToCP932 按 encoding_rs 的
// 有损语义写成十进制数字字符引用（如 "&#9312;"），不会 panic。
func EncodeNativeSaveWithPort(vm *vm.Vm[*Host], scene *stage.Scene, comment string, port bool) ([]byte, error) {
	if vm == nil {
		return nil, errors.New("minori native save: VM is nil")
	}
	data := vm.SaveData()
	data.Variables = mergeNativeSceneVariables(data.Variables, scene)
	file := format.SaveFile{
		Header: format.SaveHeader{Comment: comment},
		Body:   data,
	}
	if port {
		return format.WritePortSav(&file), nil
	}
	return format.WriteSav(&file), nil
}

// DecodeNativeSave 解析原版存档；正文必须带 script_Filename 才能确定脚本。
func DecodeNativeSave(data []byte) (*NativeSave, error) {
	file, err := format.ReadSaveFile(data)
	if err != nil {
		return nil, err
	}
	script, ok := NativeSaveScript(&file.Body)
	if !ok {
		return nil, errors.New("minori native save: 缺少 script_Filename")
	}
	return &NativeSave{Header: file.Header, Data: &file.Body, Script: script}, nil
}

// NativeSaveScript 从变量表取脚本名；nil 或缺少键时返回 false。
func NativeSaveScript(data *format.SaveData) (string, bool) {
	if data == nil {
		return "", false
	}
	for _, kv := range data.Variables {
		if kv.Key == "script_Filename" {
			return kv.Value, true
		}
	}
	return "", false
}

// nativeSceneVariables 按固定顺序返回舞台附加键，与 Runtime.sceneSystem 等价。
//
// 这里重新实现一份而不是复用 Runtime 的方法：NativeSave 是与运行时无关的
// 纯转换层，调用方只持有 vm 和 scene。顺序固定是为了让同一状态每次写出的
// 变量表完全一致（map 迭代顺序不确定，不能直接用 map）。
func nativeSceneVariables(scene *stage.Scene) []format.KeyValue {
	if scene == nil {
		return nil
	}
	var out []format.KeyValue
	add := func(key, value string) {
		out = append(out, format.KeyValue{Key: key, Value: value})
	}
	if scene.Frame==stage.FinderFrame { add("frameParam",strconv.FormatInt(scene.Finder.Centis,10)) }
	if scene.Tr.Mask != "" {
		add("tr_Mask", scene.Tr.Mask)
	}
	if !scene.NamedLayers.IsEmpty() {
		if value, err := stage.EncodeNamedLayers(scene.NamedLayers); err == nil {
			add(stage.NamedLayersSaveKey, value)
		}
	}
	if len(scene.ActiveChars) > 0 {
		if value, err := stage.EncodeActiveChars(scene.ActiveChars); err == nil {
			add(stage.ActiveCharsSaveKey, value)
		}
	}
	if scene.Walk != nil {
		if value, err := stage.EncodeWalkScroll(scene.Walk); err == nil {
			add(stage.WalkScrollSaveKey, value)
		}
	}
	return out
}

// mergeNativeSceneVariables 保留 VM 变量表的原顺序，再按固定顺序追加舞台键。
//
// 重复键以舞台值为准：先删掉所有旧条目再追加。原版读档是按顺序覆盖，
// 保留两个同名键虽然也能工作，但会让写出的文件依赖旧顺序；先去重后追加
// 可以保证输出确定，也方便测试比较。
func mergeNativeSceneVariables(vars []format.KeyValue, scene *stage.Scene) []format.KeyValue {
	extras := nativeSceneVariables(scene)
	if len(extras) == 0 {
		return vars
	}
	out := make([]format.KeyValue, 0, len(vars)+len(extras))
	out = append(out, vars...)
	for _, extra := range extras {
		kept := out[:0]
		for _, kv := range out {
			if kv.Key != extra.Key {
				kept = append(kept, kv)
			}
		}
		out = append(kept, extra)
	}
	return out
}
