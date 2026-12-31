package engine

import (
	"bufio"
	"os"
	"strings"

	"kizuna/enginego/core/textcodec"
)

// gameTextEncoding 从 System39.ini 的标题识别 GBK 汉化。只检测标题，
// 因为同一份配置里的 Regist 和注释可能保留原版 CP932。
func gameTextEncoding(initPath string) CharacterEncoding {
	if initPath == "" {
		return ShiftJIS
	}
	file, err := os.Open(initPath)
	if err != nil {
		return ShiftJIS
	}
	defer file.Close()

	lines := bufio.NewScanner(file)
	for lines.Scan() {
		key, value, ok := strings.Cut(lines.Text(), "=")
		if ok && strings.EqualFold(strings.TrimSpace(key), "GameTitleName") {
			return titleEncoding(strings.Trim(strings.TrimSpace(value), "\""))
		}
	}
	return ShiftJIS
}

func titleEncoding(title string) CharacterEncoding {
	bytes := []byte(title)
	if textcodec.DetectTextEncoding(bytes) != textcodec.Gbk ||
		textcodec.ScoreGBK(bytes)-textcodec.ScoreCP932(bytes) < 8 {
		return ShiftJIS
	}
	decoded := textcodec.DecodeGBK(bytes)
	if strings.ContainsRune(decoded, '\uFFFD') {
		return ShiftJIS
	}
	return GBK
}


// 汉化包可能替换正文而保留原版系统提示。仅对命令内的提示字符串
// 判断日文码页，字符串变量与正文始终遵循游戏的活动编码。
func (e *Engine) decodeDialogLiteral(raw string) string {
	if e.Encoding == GBK && textcodec.DetectTextEncoding([]byte(raw)) == textcodec.Cp932 {
		return textcodec.DecodeCP932([]byte(raw))
	}
	return e.toUTF8(raw)
}

func (e *Engine) encodePromptText(text string) (string, error) {
	switch e.Encoding {
	case GBK:
		encoded, err := textcodec.EncodeGBK(text)
		return string(encoded), err
	case UTF8:
		return text, nil
	default:
		encoded, err := textcodec.EncodeCP932(text)
		return string(encoded), err
	}
}
