package rt

import (
	"math"
	"strconv"
	"strings"
)

// 运行核的杂项工具（数值解析/浮点运算），与命令语义无直接关系。

func fmtSscanFloat(s string, out *float64) (int, error) {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0, err
	}
	*out = v
	return 1, nil
}

func mathSqrt(v float64) float64 { return math.Sqrt(v) }
