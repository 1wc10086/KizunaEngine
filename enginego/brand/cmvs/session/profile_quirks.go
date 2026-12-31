// 对应 Rust profile/quirks.rs：按已验证可执行文件绑定的构建级 quirk 注册表。
// 表里每一项都要求 (id, base, sha256) 三元组同时吻合，避免把 quirk 套到改过的 exe 上。
package session

// InspectedBuild 是已独立检查过运行时 quirk 或存档布局的构建标签。
type InspectedBuild int

const (
	InspectedCvns20040515 InspectedBuild = iota
	InspectedCvns20040730
	InspectedCvns20050216
	InspectedCvns20050727
	InspectedCvns20060721
	InspectedCmvs20070119
	InspectedCmvs20071117
	InspectedCmvs20080719
	InspectedCmvs20080903
	InspectedCvns20090203
	InspectedCmvs20090815
	InspectedCmvs20100314
	InspectedCmvs20101211
	InspectedCmvs20110525
	InspectedCmvs20120309
	InspectedCmvs20130131
	InspectedCmvs20140217
	InspectedCmvs20150405
	InspectedCmvs20160201
	InspectedCmvs20171114
	InspectedCmvs20171129
	InspectedCmvs20190305
	InspectedCmvs20190405
	InspectedCmvs20211006
	InspectedCmvs20221105
)

// buildIdentity 对应 Rust 的 BuildIdentity。
type buildIdentity struct {
	Build  InspectedBuild
	ID     string
	Base   *string
	SHA256 [32]byte
}

// inspectedBuilds 与 quirks.rs 的 INSPECTED_BUILDS 逐条一致（顺序也一致）。
var inspectedBuilds = []buildIdentity{
	{InspectedCvns20040515, "cvns-20040515", profileOptString("cmvs-20160201"), profileSHA256("8d5abea307067f2789ae3a7fb4a9cd09aa4e48393a06e3d172ca4250dc56274f")},
	{InspectedCvns20040730, "cvns-20040730", profileOptString("cmvs-20160201"), profileSHA256("2bfcb306f094a3968af7bc88e37a091305c628b06ddfbf0fce14268d66bf3a07")},
	{InspectedCvns20050216, "cvns-20050216", profileOptString("cmvs-20160201"), profileSHA256("1e0d17db759650c32e94a9bc1eb6a143463df22638fba687b420644dce969e42")},
	{InspectedCvns20050727, "cvns-20050727", profileOptString("cmvs-20160201"), profileSHA256("fd475dda79e4a559d934b214494d314539915afde7a910b3d35269dd9cd4a028")},
	{InspectedCvns20060721, "cvns-20060721", profileOptString("cmvs-20160201"), profileSHA256("07c256a2a536cb310ccc9ef2ba5457d4d1e807e01677c4c7aaab48f80a05cfe9")},
	{InspectedCmvs20070119, "cmvs-20070119", profileOptString("cmvs-20160201"), profileSHA256("5ce421db393cbc5ca443fa405c5a9e31c348416109cb1279d91718f490c0e602")},
	{InspectedCmvs20071117, "cmvs-20071117", profileOptString("cmvs-20160201"), profileSHA256("caff7901a7dc4ec963d7fde358028cdd68dfd87fc7925c9715a20e7a5f36d02b")},
	{InspectedCmvs20080719, "cmvs-20080719", profileOptString("cmvs-20160201"), profileSHA256("afe3b3a895e7b3ba5f78e6f6464296f1d028e87307c8de5a568b88fd6086491e")},
	{InspectedCmvs20080903, "cmvs-20080903", profileOptString("cmvs-20160201"), profileSHA256("f77ecbfd39d1076c66915544d73b9c2d2c5876fbabeaef3d589050b6094d13ac")},
	{InspectedCvns20090203, "cvns-20090203", profileOptString("cmvs-20160201"), profileSHA256("8e6044466b928d77f0a94a0d0f32fe48190596bf628115598881c2aa3a4885aa")},
	{InspectedCmvs20090815, "cmvs-20090815", profileOptString("cmvs-20160201"), profileSHA256("36fa780a5d2b8df4ac6a6e48a2f78708b79aa10d22eb575a5ae74742d902f71a")},
	{InspectedCmvs20100314, "cmvs-20100314", profileOptString("cmvs-20160201"), profileSHA256("97575da34a284fa534084ca8452741e0e176650f3396308f92c2c8cf7ffc9bc8")},
	{InspectedCmvs20101211, "cmvs-20101211", profileOptString("cmvs-20160201"), profileSHA256("158409c71cf14c3dedb7d051585e5f48e56dbc621bb19e56d084cd4fe8d4352f")},
	{InspectedCmvs20110525, "cmvs-20110525", profileOptString("cmvs-20160201"), profileSHA256("9870e6d5cbd5242b9c686aae20fe10697e87328a66d322cfdb2c80021cb645c5")},
	{InspectedCmvs20120309, "cmvs-20120309", profileOptString("cmvs-20160201"), profileSHA256("f93d90d45dad95588f91425fa5d4fe20be0d97e1978ccb4ae0e83ca6e09aa15e")},
	{InspectedCmvs20130131, "cmvs-20130131", profileOptString("cmvs-20160201"), profileSHA256("637d2928efab89e7b5fc68b2d0801cfdefbfa65558b69378580c145c52b8c05b")},
	{InspectedCmvs20140217, "cmvs-20140217", profileOptString("cmvs-20160201"), profileSHA256("04e37c27be28aa0ffe5661a2757e766488316ccdb8c8698da2ea7677675b5aaa")},
	{InspectedCmvs20150405, "cmvs-20150405", profileOptString("cmvs-20160201"), profileSHA256("d1c4ade9551b827b8e401fc10f68a73e2525a67a217b63747898f5797894911d")},
	{InspectedCmvs20160201, "cmvs-20160201", nil, profileSHA256("dc74d2001387ae1aefbdc4204216de5ebb9d3896009280720c4e7a91b42d84f5")},
	{InspectedCmvs20171114, "cmvs-20171114", profileOptString("cmvs-20160201"), profileSHA256("3bccda5d7611412c6938c0c9b06b2195914cfb78763a53f2c235bb6479395ee0")},
	{InspectedCmvs20171129, "cmvs-20171129", profileOptString("cmvs-20160201"), profileSHA256("5f949df9b8aaa56c57594f317819b6f657f99393de65494873f08bebddb48b7f")},
	{InspectedCmvs20190305, "cmvs-20190305", profileOptString("cmvs-20160201"), profileSHA256("02b71aac3d3d1ced1d0312b6c37748cf12df9cffd9585fb07787e6ca43199f00")},
	{InspectedCmvs20190405, "cmvs-20190405", profileOptString("cmvs-20160201"), profileSHA256("c1742b5873e6d03f5cc7bc6f5b3b23655ec67e7cddf307deefa75349caed33be")},
	{InspectedCmvs20211006, "cmvs-20211006", profileOptString("cmvs-20160201"), profileSHA256("58e993a82e741ea73d3d1b5d89363dcaf435e72e6d505324e1de0c0ba5486631")},
	{InspectedCmvs20221105, "cmvs-20221105", profileOptString("cmvs-20160201"), profileSHA256("dfbabd2abac5055d3ab2144a983b6c441b87b294d19607e9a4829e2ea954e86c")},
}

// profileOptStringEqual 比较两个 Option<&str> 形态的值。
func profileOptStringEqual(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// InspectedBuild 对应 EngineProfile::inspected_build：只有 id、base 与登记的
// 可执行文件 SHA-256 全部吻合时才返回已验证的构建标签。
func (p *EngineProfile) InspectedBuild() (InspectedBuild, bool) {
	for _, entry := range inspectedBuilds {
		if p.ID == entry.ID && profileOptStringEqual(p.Base, entry.Base) && p.Binary(entry.SHA256) != nil {
			return entry.Build, true
		}
	}
	return 0, false
}

// InitialGlobals 对应 EngineProfile::initial_globals：加载器清零的 bank 大小，
// 依次是 integer/bit/float/string。按声明的 profile id 而不是 InspectedBuild 判定，
// 因为合成的启动 profile 会复用规范 id 而没有真实 exe 哈希。
func (p *EngineProfile) InitialGlobals() ([4]uint32, bool) {
	switch p.ID {
	case "cmvs-20071117", "cmvs-20080719", "cmvs-20080903", "cmvs-20090815",
		"cmvs-20100314", "cmvs-20101211", "cmvs-20110525", "cmvs-20120309",
		"cmvs-20130131", "cmvs-20140217", "cmvs-20150405", "cmvs-20160201",
		"cmvs-20171114", "cmvs-20171129", "cmvs-20190305", "cmvs-20190405",
		"cmvs-20211006", "cmvs-20221105":
		return [4]uint32{4096, 262144, 2048, 128}, true
	// docs/games/puriring：.data 文件字节止于 0x4ae000；bank 在 0x4b6708、
	// 0x4dc710（0x8000 字节压缩位，展开后 0x440be0）、0x4da710、0x4ba710。
	case "cmvs-20070119":
		return [4]uint32{4096, 262144, 2048, 128}, true
	// docs/games/maji/README.md（sub_411670/sub_412170）、majifd/README.md（sub_4117E0）、
	// aki/README.md（sub_412980/sub_411F00）、akifd/README.md（sub_412FE0/sub_413AC0）与
	// miharu/README.md：整数 4096，位 0x8000*8=262144，浮点 0，字符串 256。
	case "cvns-20040515", "cvns-20040730", "cvns-20050216", "cvns-20050727",
		"cvns-20060721", "cvns-20090203":
		return [4]uint32{4096, 262144, 0, 256}, true
	}
	return [4]uint32{}, false
}

// UsesLegacySineModes 对应 EngineProfile::uses_legacy_sine_modes：
// 独立检查过的 x86 正弦插值（docs/games/{asukimi,harouse}）。
func (p *EngineProfile) UsesLegacySineModes() bool {
	b, ok := p.InspectedBuild()
	if !ok {
		return false
	}
	switch b {
	case InspectedCmvs20071117, InspectedCmvs20080719, InspectedCmvs20080903,
		InspectedCmvs20090815, InspectedCmvs20100314:
		return true
	}
	return false
}

// UsesWindowFullMove 对应 EngineProfile::uses_window_full_move：
// 用户 INI 是否读写 SYSTEM_INFO.WINDOW_FULL_MOVE_USE。
func (p *EngineProfile) UsesWindowFullMove() bool {
	b, ok := p.InspectedBuild()
	return ok && b == InspectedCmvs20070119
}

// UsesLegacyWindowSizeINI 对应 EngineProfile::uses_legacy_window_size_ini：
// 屏幕尺寸是读 CMVS_SYSTEM_MAIN.WINDOW_SIZE 而不是 WINDOW_RESOLVING.BASE。
func (p *EngineProfile) UsesLegacyWindowSizeINI() bool {
	b, ok := p.InspectedBuild()
	if !ok {
		return false
	}
	switch b {
	case InspectedCvns20040515, InspectedCvns20040730, InspectedCvns20050216,
		InspectedCvns20050727, InspectedCvns20060721, InspectedCvns20090203,
		InspectedCmvs20070119, InspectedCmvs20071117, InspectedCmvs20080719,
		InspectedCmvs20080903, InspectedCmvs20090815, InspectedCmvs20100314:
		return true
	}
	return false
}
