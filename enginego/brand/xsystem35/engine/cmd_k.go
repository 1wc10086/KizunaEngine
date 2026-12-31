// K 系列命令：cmdk.c 的忠实移植。
//
// 对应上游 src/cmdk.c，实现 KI/KK/KN/KP/KQ/KR/KW。这些命令全部是网络子系统的
// 薄封装，而本移植所对应的 SDL2 版 network.c 本身就是空实现（函数返回 0 或
// 什么都不做），所以命令侧同样只保留参数读取顺序与写回 0 的语义。
//
// network.c 没有单独拆文件：它只有几行桩代码，cmdk.c 是本移植里唯一的调用者。
// 下面保留 networkCreateChannel 等同名函数，命令代码仍与上游一样通过它们访问
// 网络层，将来替换成真实实现时不需要改命令。
//
// TRACE_UNIMPLEMENTED() 是上游调试构建的日志，不影响语义，本移植省略。
package engine

// networkCreateChannel 对应 network.c 的 network_create_channel。
// SDL2 版是桩：不建监听端口，直接返回 0（通道号）。
func networkCreateChannel(portNum, userMax int) int { return 0 }

// networkClose 对应 network.c 的 network_close：桩，什么也不做。
func networkClose(userNum int) {}

// networkGetChannel 对应 network.c 的 network_get_channel：桩，返回 0。
func networkGetChannel() int { return 0 }

// networkGetUserState 对应 network.c 的 network_get_user_state：桩，返回 0。
func networkGetUserState(num int) int { return 0 }

// networkCheckBuffer 对应 network.c 的 network_check_buffer：桩，返回 0。
func networkCheckBuffer() int { return 0 }

// networkReadBuffer 对应 network.c 的 network_read_buffer：桩，不写数据。
func networkReadBuffer(v *VMVar) {}

// networkWriteBuffer 对应 network.c 的 network_write_buffer：桩，不发数据。
func networkWriteBuffer(v *VMVar, cnt int) {}

// commandKI 对应 cmdk.c 的 commandKI：创建/连接网络通道。
func (e *Engine) commandKI() {
	v := e.getCaliVariable()
	portNum := e.getCaliValue()
	userMax := e.getCaliValue()

	if v != nil {
		*v = VMVar(networkCreateChannel(portNum, userMax))
	}
}

// commandKK 对应 cmdk.c 的 commandKK：断开第 use_num 个用户。
func (e *Engine) commandKK() {
	useNum := e.getCaliValue()

	networkClose(useNum)
}

// commandKN 对应 cmdk.c 的 commandKN：取得自己的连接号。
func (e *Engine) commandKN() {
	v := e.getCaliVariable()

	if v != nil {
		*v = VMVar(networkGetChannel())
	}
}

// commandKP 对应 cmdk.c 的 commandKP：查询接收缓冲是否有数据。
func (e *Engine) commandKP() {
	v := e.getCaliVariable()

	if v != nil {
		*v = VMVar(networkCheckBuffer())
	}
}

// commandKQ 对应 cmdk.c 的 commandKQ：查询某用户是否已连接。
func (e *Engine) commandKQ() {
	v := e.getCaliVariable()
	userNum := e.getCaliValue()

	if v != nil {
		*v = VMVar(networkGetUserState(userNum))
	}
}

// commandKR 对应 cmdk.c 的 commandKR：从接收缓冲读数据到变量数组。
func (e *Engine) commandKR() {
	v := e.getCaliVariable()

	networkReadBuffer(v)
}

// commandKW 对应 cmdk.c 的 commandKW：把变量数组里的数据发送出去。
func (e *Engine) commandKW() {
	v := e.getCaliVariable()
	num := e.getCaliValue()

	networkWriteBuffer(v, num)
}
