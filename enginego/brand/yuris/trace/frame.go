package trace

import (
	"bytes"
	"encoding/json"
	"fmt"

	"kizuna/enginego/brand/yuris/diag"
)

// 帧描述记录(对应参考 yu-trace 的 ③ `frame` / `frame_description`)。
//
//
// 本移植的录制是**自己的 schema 1**,不是上游 schema 5:封套与载荷字段
// 按本包的需求裁剪过。这里把上游 `frame_description` 的**语义形态**接进来
// (level / display 摘要 / 计数),让将来要用屏幕级对拍时有落点;但绝不
// 声称两者可互换 —— 若要与官方采集器逐字段比,必须另做 schema 5 的读写。
//
// level 的两种取值与上游一致:
//   - event: 事件级帧语义(规范化 display JSON 的摘要);
//   - screen: 屏幕级(截图摘要,`display` 可省略为纯摘要)。
//
// 关键约束(与上游 §4.4 的规则同型):
//  1. display 非 null 时,`display_sha256` 必须等于**规范化文本**的 SHA-256;
//     不一致 = `trace.record.schema`(拒绝把摘要与内容不一致的记录写出去);
//  2. display 为 null 时摘要必填;
//  3. 规范化只去掉 JSON 空白,保持对象键序与数组顺序 —— 同一输入两次写入
//     必须逐字节一致;
//  4. 封套 frame 与载荷 frame 必须相等(由写出函数保证)。

// FrameLevel 是帧描述的等级。
type FrameLevel int

const (
	// FrameLevelEvent 是事件级(帧语义层)。
	FrameLevelEvent FrameLevel = iota
	// FrameLevelScreen 是屏幕级(只证明"画面摘要")。
	FrameLevelScreen
)

func (l FrameLevel) String() string {
	if l == FrameLevelScreen {
		return "screen"
	}
	return "event"
}

// FrameDescription 是调用方要写入的一帧描述。
type FrameDescription struct {
	Frame uint64
	Level FrameLevel
	// PassCount / OpCount / ExecutableOps / SkippedOps 是渲染统计;
	// 屏幕级在引擎外部不可观测时写 0(不谎称是实测 0)。
	PassCount     uint32
	OpCount       uint64
	ExecutableOps uint64
	SkippedOps    uint64
	// DisplayJSON 是规范化 display JSON(可为 nil = 纯摘要)。
	DisplayJSON []byte
	// DisplayHash 是调用方提供的摘要;为空时由 DisplayJSON 计算。
	DisplayHash string
}

// RecordFrameDescription 校验并写出一条帧描述记录。
//
// 返回的诊断在摘要与内容不一致时是 Fatal:一条"摘要对不上内容"的帧记录
// 比没有更糟 —— 消费方会把它当成已验证的画面事实。
func (r *Recorder) RecordFrameDescription(desc FrameDescription) diag.Diag {
	payload, d := buildFramePayload(desc)
	if d.Code != "" {
		return d
	}
	r.emit(Record{Frame: desc.Frame, Sub: SubFrame, Kind: KindFrameDescription, Payload: payload})
	return diag.Diag{}
}

// FrameDescriptionPayload 是校验/规范化后的载荷(供不写流的调用方使用)。
func FrameDescriptionPayload(desc FrameDescription) (Payload, diag.Diag) {
	return buildFramePayload(desc)
}

func buildFramePayload(desc FrameDescription) (Payload, diag.Diag) {
	out := Payload{
		Frame:         desc.Frame,
		Level:         desc.Level.String(),
		PassCount:     desc.PassCount,
		OpCount:       desc.OpCount,
		ExecutableOps: desc.ExecutableOps,
		SkippedOps:    desc.SkippedOps,
	}
	if len(desc.DisplayJSON) == 0 {
		if desc.DisplayHash == "" {
			return Payload{}, diag.WithDetail(
				diag.Fatal(diag.CodeTraceSchema, diag.BoundaryFormat),
				"frame description 需要 display JSON 或 display_sha256")
		}
		if !validSHA256(desc.DisplayHash) {
			return Payload{}, diag.WithDetail(
				diag.Fatal(diag.CodeTraceSchema, diag.BoundaryFormat),
				"display_sha256 %q 不是 64 位小写十六进制", desc.DisplayHash)
		}
		out.DisplayHash = desc.DisplayHash
		return out, diag.Diag{}
	}
	canonical, d := CanonicalDisplayJSON(desc.DisplayJSON)
	if d.Code != "" {
		return Payload{}, d
	}
	hash := Sha256Hex([]byte(canonical))
	if desc.DisplayHash != "" {
		if !validSHA256(desc.DisplayHash) {
			return Payload{}, diag.WithDetail(
				diag.Fatal(diag.CodeTraceSchema, diag.BoundaryFormat),
				"display_sha256 %q 不是 64 位小写十六进制", desc.DisplayHash)
		}
		if desc.DisplayHash != hash {
			return Payload{}, diag.WithDetail(
				diag.Fatal(diag.CodeTraceSchema, diag.BoundaryFormat),
				"display_sha256 %s 与规范化 display JSON 的摘要 %s 不一致", desc.DisplayHash, hash)
		}
	}
	out.DisplayJSON = canonical
	out.DisplayHash = hash
	return out, diag.Diag{}
}

// CanonicalDisplayJSON 去掉 JSON 结构性空白,保持键序与数组顺序。
//
// 为什么手写而不是 json.Compact:encoding/json 的 Compact 会保留键序,
// 但先把结果解成 interface{} 再序列化就会按 map 排序 —— 上游明确要求
// **键序是语义的一部分**,所以这里只在字符串外剥离空白,一个字符都不重排。
//
// 判据:合法 JSON 的最外层必须是对象或数组;其它形态直接拒绝,避免把
// "随手一段文本"当成 display 内容摘要下来。
func CanonicalDisplayJSON(raw []byte) (string, diag.Diag) {
	text := bytes.TrimSpace(raw)
	if len(text) == 0 || text[0] != '{' && text[0] != '[' {
		return "", diag.WithDetail(diag.Fatal(diag.CodeTraceSchema, diag.BoundaryFormat),
			"display JSON 必须是对象或数组")
	}
	// Compact validates the complete input without decoding/reordering keys or
	// modifying the original string and number representations.
	var compact bytes.Buffer
	if err := json.Compact(&compact, text); err != nil {
		return "", diag.WithDetail(diag.Fatal(diag.CodeTraceSchema, diag.BoundaryFormat),
			"display JSON 无效: %v", err)
	}
	return compact.String(), diag.Diag{}
}

// validSHA256 校验 64 位小写十六进制。
func validSHA256(text string) bool {
	if len(text) != 64 {
		return false
	}
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c >= '0' && c <= '9' || c >= 'a' && c <= 'f' {
			continue
		}
		return false
	}
	return true
}

// String 是帧描述的人类可读形式(诊断用)。
func (d FrameDescription) String() string {
	return fmt.Sprintf("frame=%d level=%s ops=%d/%d skipped=%d",
		d.Frame, d.Level, d.ExecutableOps, d.OpCount, d.SkippedOps)
}
