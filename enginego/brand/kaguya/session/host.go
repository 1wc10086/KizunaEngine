package session

// host 是 vm.Host 的实现，包住 Session。
//
// 为什么不让 Session 直接实现 vm.Host：core.Engine 要求 Text() 和
// Save(slot, title)，而 vm.Host 要求 Text(cmd) 和 Save(slot)，
// 同名不同签名在同一个类型上不可能共存。用一个只含指针的小包装类型，
// 外层的同名方法自然遮蔽内嵌 Session 的方法（Go 的深度规则），
// 两边都保持自己的接口形状。
type host struct {
	*Session
}
