package format

// 脚本源文件 #include 展开：在 VM 建立标签索引之前把被包含文件按顺序展开。
// 游戏资源始终只读。

import (
	"fmt"
	"strings"
)

// ExpandIncludes 把 root 里的 `#include "目标"` 行递归替换成目标脚本的节点，
// 并重新编号每一行的 Line。
//
// load 负责按名字读取被包含的脚本；循环包含、过深嵌套、空目标和展开后过大
// 都返回错误。
func ExpandIncludes(name string, root ScriptIR, load func(string) (ScriptIR, error)) (ScriptIR, error) {
	output := ScriptIR{}
	stack := []string{}
	if err := expandIncludes(name, root, &stack, &output, load); err != nil {
		return ScriptIR{}, err
	}
	return output, nil
}

func expandIncludes(name string, ir ScriptIR, stack *[]string, output *ScriptIR, load func(string) (ScriptIR, error)) error {
	key := strings.ToLower(name)
	if len(*stack) >= 32 {
		return fmt.Errorf("recursive Minori #include: %v -> %s", *stack, name)
	}
	for _, active := range *stack {
		if active == key {
			return fmt.Errorf("recursive Minori #include: %v -> %s", *stack, name)
		}
	}
	*stack = append(*stack, key)
	for _, node := range ir.Nodes {
		target := ""
		isInclude := false
		if node.Kind.Tag == NodeKindRaw && node.Kind.Raw != nil {
			if rest, ok := strings.CutPrefix(node.Kind.Raw.Text, "#include"); ok {
				// #include 之后必须是空白，避免把 #includeX 误当包含。
				if rest != "" {
					r := []rune(rest)[0]
					if isRustSpace(r) {
						target = strings.TrimSpace(rest)
						isInclude = true
					}
				}
			}
		}
		if !isInclude {
			if len(output.Nodes) >= 1_000_000 {
				return fmt.Errorf("expanded Minori script too large")
			}
			node.Line = uint32(len(output.Nodes) + 1)
			output.Nodes = append(output.Nodes, node)
			continue
		}
		target = strings.Trim(target, "\"")
		if target == "" {
			return fmt.Errorf("empty #include in %s", name)
		}
		next, err := load(target)
		if err != nil {
			return err
		}
		if err := expandIncludes(target, next, stack, output, load); err != nil {
			return err
		}
	}
	*stack = (*stack)[:len(*stack)-1]
	return nil
}
