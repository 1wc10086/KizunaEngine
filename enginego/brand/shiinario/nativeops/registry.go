package nativeops

// nativeRegistry maps a whole-routine signature (X86Routine's uppercase SHA-1
// hex) to its Go implementation. It is built once at package load and never
// mutated afterwards, so a machine only needs its own entry-address cache.
var nativeRegistry map[string]*nativeEntry

func lookupNative(signature string) *nativeEntry {
	entry, ok := nativeRegistry[signature]
	if !ok {
		return nil
	}
	return entry
}

// register adds one implementation under one or more signatures. Later calls
// replace earlier entries, as ScnVm's register calls do.
func register(name string, run runFunc, signatures ...string) {
	entry := &nativeEntry{name: name, run: run}
	for _, signature := range signatures {
		nativeRegistry[signature] = entry
	}
}

// thumbnailRun binds the fixed block size, output size and input stride of a
// ScnVm::Thumbnail call. dstStride is always 0 (rows one after the other).
func thumbnailRun(block, columns, rows, stride int32) runFunc {
	return func(c *nativeCtx) {
		c.thumbnail(block, columns, rows, c.arg(0), c.arg(4), stride, 0)
	}
}

func init() {
	nativeRegistry = make(map[string]*nativeEntry)

	// ---- ScnVm.NativeKernels.cpp: the scalar kernels ----

	// Sorcery Jokers' 3:2 movie enlargement.
	register("movie 3:2", func(c *nativeCtx) { c.enlargeMovie() },
		"5CACF83E36A7430DE10BFB2C07321C6A72C6CC87")
	// Re:Rem Plus / Maki Fes! compare16.
	register("compare16", func(c *nativeCtx) { c.compare16() },
		"EE95B19696EABB2722809AF27EBEFAD9A6266667")
	// blend32 (Oreimo, Ero-On!, Saimin Seikatsu, Oshikake! Entremets).
	register("blend32", func(c *nativeCtx) { c.blend32() },
		"A4344EBEFD9887DE875827C5FC8F01C6DC49DEEF",
		"4A177932B7CDFCE9D2FBC516D15DCB24243F0A00",
		"9B44AD3EA3AFD3BEE7FA87EF120DEC2088989FA9",
		"F4220D18813B1FBCD4BFE3D56FFECD202AA02DD8",
		"90834B46E06DDF6F1A5B9C1A047BE31C57D4543E")
	// shift32 (Pure Love!, Saimin Seikatsu, Tenki Ane, Ryoumaden).
	register("shift32", func(c *nativeCtx) { c.shift32() },
		"5763B8B12978519D193DA1B8FA85C2C96E97DB7D",
		"F88736CDB18021E599B041F6292C7AF13E8A3A62",
		"3DE0BCE4BBB357845B1904CC42BB34A763AE9FA2")
	// rulealpha with the mask's direction argument.
	register("rulealpha", func(c *nativeCtx) { c.ruleAlpha(c.arg(10) != 0) },
		"42BE6C919F9A6508C03AAA5B66020C3951CC7C05",
		"5D646499AC90624AAED39ACAC0A3AD67B53C2A81",
		"60E811498D402206EC8562EE495A115C4A828B79")
	// rulealpha (Can Fes!) without a direction argument.
	register("rulealpha", func(c *nativeCtx) { c.ruleAlpha(false) },
		"8100FD05AC66CFA023418D590A8F2FA1C8B678D1")

	// ---- ScnVm.NativeRoutines.cpp: the general scalar routines ----

	// Aneiro / Yakata Jukujo: a lone "ret".
	register("ret", func(c *nativeCtx) { c.ret() },
		"381CEBC19F264AFD8F65390B065E73D7B30254FC",
		"C49DE09449A81731B285F35FC93040BE5AF17321")
	// CPUID.
	register("cpuid", func(c *nativeCtx) { c.cpuid() },
		"B6FF80115E4E2727617C10E780653984637EDB0D",
		"9C94055F3764EB20CCEA440A6A01BE9363DBC93F",
		"7D1E7B64EF418410F6DABE10BF9F76C14E607314")

	// Thumbnails from an 800x600 BGR picture (rows 2400 bytes apart unless said).
	register("thumbnail", thumbnailRun(8, 100, 75, 2400),
		"DCEE38C4FB3BC259CFB217ABD2D2F712B23BB57A",
		"1444F8C617F489497F12A55553446AC99F217C14")
	register("thumbnail", thumbnailRun(50, 16, 12, 2400), "1174F52A9A080EAEF9B086E491846FF3D5B35EB8")
	register("thumbnail", thumbnailRun(11, 68, 51, 2400), "4D0B738FCFB0B45B214E4DFE0C8F5F46129F0B09")
	register("thumbnail", thumbnailRun(9, 84, 63, 2400), "B51FD501F22CF51D019EF26160C1C35D6154CB2C")
	register("thumbnail", thumbnailRun(10, 76, 56, 2400), "13CE585B31BB34E5FA674268BD852030B126B3E6")
	register("thumbnail", func(c *nativeCtx) {
		c.thumbnail(5, 160, 120, c.arg(0), c.arg(4), c.arg(5), 0)
	}, "6C5DED8762FBFE6821145A7D410130EFDB95F93A")
	register("thumbnail framed", func(c *nativeCtx) {
		dst := c.arg(0)
		// WriteBytes crosses part boundaries, so no contiguity case is
		// left to the x86 code.
		fill := make([]byte, 160*120*3)
		for k := 0; k+2 < len(fill); k += 3 {
			fill[k] = 0x75
			fill[k+1] = 0xBD
			fill[k+2] = 0xCF
		}
		c.write(uint32(dst), fill)
		c.thumbnail(6, 93, 120, dst+99, c.arg(4), c.arg(5), 480)
	}, "C80A13141C4B8840B831AAAEA03BC1F2674F128D")
	register("thumbnail", thumbnailRun(7, 112, 84, 2400), "21C52517559904465696F7F765B049476EDE17BB")
	register("thumbnail", thumbnailRun(10, 80, 60, 2400),
		"98EF46C517E4F797E130C2D3003A186ACE788B2F",
		"44620AFA82F065FFCECAB61D7549DFB59A7AAB00")
	register("thumbnail", thumbnailRun(7, 108, 81, 2400), "D66C2F764B8D01328BEA19F4CC79C00982DE0486")
	register("thumbnail", thumbnailRun(9, 88, 66, 2400), "6194AF08227EE7563AB58EB6CE826BA5701B58BA")
	register("thumbnail", thumbnailRun(5, 136, 102, 2400), "5078CB31E6D32F49FD938CC42388FF33D1EBFCFF")
	register("thumbnail", thumbnailRun(8, 120, 90, 3072), "AA715CB42FE7F7AA404D60F6712DEEF3C90541F4")
	register("thumbnail", thumbnailRun(8, 160, 90, 3840), "0966DA7EF10A6BED14AAF22522DDD4473774775F")
	register("thumbnail", func(c *nativeCtx) {
		c.thumbnail(12, 64, 48, c.arg(0), c.arg(4)+0x70B0, 2400, 0)
	}, "872B9F46D054587EAFEB285FA85C83A80086485B")
	register("thumbnail", thumbnailRun(7, 104, 78, 2400),
		"406D794CB83B2D60453AF6F8308F363D17998154",
		"E911B635E098CED69A383DEBA48A1FED4FFDA179")
	register("thumbnail", thumbnailRun(3, 244, 183, 2400), "B989AD7F42B182825C37945A4E8FDB2D4805E5F9")
	register("thumbnail", thumbnailRun(8, 96, 72, 2400), "EB31FA3CE0C4767074D322AC5A636A0B5C68D427")
	register("thumbnail", thumbnailRun(8, 128, 72, 3072), "C2CDA8C5B41C97EA6C4184D8C8EE08126DF6D3F7")
	register("thumbnail", thumbnailRun(3, 232, 174, 2400), "EFC1A7C2555C74261AD0BADB864569B4BF210B9D")
	register("thumbnail", thumbnailRun(5, 160, 120, 2400), "42515BD6BA1FCC24A41CA6A734692CC90E6577DB")
	register("thumbnail", thumbnailRun(2, 400, 300, 2400), "2853439284672B39391C2DEA48F204032D81382A")
	register("thumbnail", thumbnailRun(6, 192, 108, 3840), "A358C4BDF44489F7DFB8A57F3BF7D3B7E63A31FF")
	register("thumbnail", func(c *nativeCtx) {
		c.thumbnail(8, 100, 75, c.i32(c.args.F+4), c.i32(c.args.F), 2400, 0)
	}, "FBBBFACF8D7BA58AC19D6E3581A07D1C7E6E96BB",
		"90D9CC3BB0ED87CFB81342B8E2A4EB00FDF1AB18")
	register("thumbnail", func(c *nativeCtx) {
		c.thumbnail(8, 100, 75, c.i32(c.args.F+4), c.i32(c.args.F), 2400, 2400)
	}, "D9ABA7030C439C1EE095B165A3AE1098350BD572",
		"DDCBD9B3052D1E5DBBEE7D6C0400BCA5684C7B5C")
	register("thumbnail", func(c *nativeCtx) {
		c.thumbnail(10, 80, 60, c.i32(c.args.F+4), c.i32(c.args.F), 2400, 0)
	}, "D9036751E14B2CD371970392C16FD29EB60CF5A8")
	register("thumbnail", thumbnailRun(2, 750, 420, 5760), "A15FAA3A37D529AE5C73C12F7D5647E0F9DBF7ED")
	register("thumbnail", thumbnailRun(11, 116, 65, 3840), "F9C7EC158AD7FFF292E04686FA8D4254D94CEFF1")
	register("thumbnail", thumbnailRun(5, 240, 135, 3840), "75728C1CF427254DADD9B1E12944A9352FA74A7B")
	register("thumbnail", thumbnailRun(5, 232, 130, 3840), "5AFCED6431EF9C381EDAAE59D1055B5F3DE655F7")
	register("thumbnail", thumbnailRun(3, 228, 171, 2400), "B92CFBBFE981CBC4DE6AB5295ED8BC95845A764D")
	register("thumbnail", thumbnailRun(7, 176, 99, 3840), "3921567C66959F8FBD5645C33784193E86699A85")
	register("thumbnail", thumbnailRun(10, 76, 57, 2400), "913817CA94DE3A84D624A9047C4F36FE533497E6")
	register("thumbnail", thumbnailRun(6, 128, 96, 2400), "86B517E8D48A7D8B821797BA9CDFE991A5FE1A30")
	register("thumbnail", thumbnailRun(2, 856, 482, 5760), "1B616D8D7564F0A1C77F845271C312CE3B4D7158")
	register("thumbnail", thumbnailRun(4, 180, 135, 2400), "785A46B3591A9D74328538693E78796F8A4FAA4E")

	// Rows copied row by row.
	register("rows 104 x 78", func(c *nativeCtx) {
		c.copyRows(c.arg(1), 2400, c.arg(0), 312, 78, 312)
	}, "051CABA443EBCE28334111E6AF738B88F7FA7EB3",
		"C003D60A4E7F37520E7404C93B6592FCB4123B9A")
	register("rows 244 x 183", func(c *nativeCtx) {
		c.copyRows(c.arg(1), 2400, c.arg(0), 732, 183, 732)
	}, "6BA61D3CAF2525A790BFE440BE6267D30CD8BC65")
	register("rows 96 x 72", func(c *nativeCtx) {
		c.copyRows(c.arg(1), 2400, c.arg(0), 288, 72, 288)
	}, "C4E2EF445D41ADB0A605D700A9FD74D4FD8C18F7")
	register("rows 128 x 72", func(c *nativeCtx) {
		c.copyRows(c.arg(1), 3072, c.arg(0), 384, 72, 384)
	}, "3019CA5FA1E524962E1B3635A4543A9F0174646C")
	register("rows 750 x 420", func(c *nativeCtx) {
		c.copyRows(c.arg(0), 2250, c.arg(4), 5760, 420, 2250)
	}, "EDC2AAF8FECE0B007FE9E8E6A84DB7491C835855")
	register("rows 750 x 420", func(c *nativeCtx) {
		c.copyRows(c.arg(1), c.arg(2), c.arg(0), 2250, 420, 2250)
	}, "9AAFA46F7AE7F2DC37E76C780EDEC870012BB309")
	register("rows", func(c *nativeCtx) {
		c.copyRows(c.arg(1), 3840, c.arg(0), 348, 65, 348)
	}, "703F2D11977DBC27CBAF7A16F1EC6D9A2212CB62")
	register("rows", func(c *nativeCtx) {
		c.copyRows(c.arg(1), 3840, c.arg(0), 720, 135, 720)
	}, "21DFA52521953EAFA0CFA2FED49D420C0D21CF52")
	register("rows", func(c *nativeCtx) {
		c.copyRows(c.arg(1), c.arg(2), c.arg(0), 720, 135, 720)
	}, "E0E81F9785A0F274BCC8FD6AB2B644AF349B9ADC")
	register("rows", func(c *nativeCtx) {
		c.copyRows(c.arg(1), 3072, c.arg(0), 450, 84, 450)
	}, "1B4BCE0BEC3B4D1CD9E7C9606521224E6C26C6B4")
	register("rows", func(c *nativeCtx) {
		c.copyRows(c.arg(1), 3840, c.arg(0), 528, 99, 528)
	}, "16F409F8E433571CD49C781CBDA5B49C512E8D1A")
	register("rows 856 x 482", func(c *nativeCtx) {
		c.copyRows(c.arg(1), c.arg(2), c.arg(0), 2568, 482, 2568)
	}, "BE88BAA40723DF58AAAA5A38831998ACFDCB399D")
	register("rows 800 x 600", func(c *nativeCtx) {
		c.copyRows(c.arg(0), 2404, c.arg(1), c.arg(2), 600, 2400)
	}, "898465C22E15FBF0D02AD2A6C5623B0AF255F563")
	register("rows 600 x 768", func(c *nativeCtx) {
		c.copyRows(c.arg(0), 1804, c.arg(1), c.arg(2), 768, 1800)
	}, "9A0775F5654972C34D2357ABD82214859F14FEB0")
	register("rows 160 x 120", func(c *nativeCtx) {
		c.copyRows(c.arg(1), c.arg(2), c.arg(0), 480, 120, 480)
	}, "DFE54F40674DA1E42091F040F59F6646A607BCB8")

	// Rows 2404 / 1924 bytes apart (dst rows bytes+4 apart, src rows joined).
	register("rows600", func(c *nativeCtx) { c.rowsApartCopy(600, 2400) },
		"F1057FFC43DC4027C0B8A90D039081D9AB4A4FF0",
		"87545B986579B5F66308666715D8D25592FF6D1D",
		"8514C2A5241A1CFDC4981987E33A1E03B24861AC")
	register("rows480", func(c *nativeCtx) { c.rowsApartCopy(480, 1920) },
		"E51CCAE189F93155F5E0562C60F9A57E317E5E36")

	// Block copies: src rows joined, dst rows stride apart.
	register("block", func(c *nativeCtx) { c.blockCopy(171, 684, 2400) }, "43862B03B539BDA7DBE46167C012CC16EE5201EE")
	register("block", func(c *nativeCtx) { c.blockCopy(96, 384, 2400) }, "43DB3C7C5C48ECE26C893C11BC799DDD277F798E")
	register("block", func(c *nativeCtx) { c.blockCopy(57, 228, 2400) }, "488E0AD30804471203F455834EE0B05BEBAD18F9")
	register("block", func(c *nativeCtx) { c.blockCopy(99, 528, c.arg(2)) }, "ED1030CF4AA1E917815C2F5727CA53CCB0FC85A6")
	register("block", func(c *nativeCtx) { c.blockCopy(78, 312, c.arg(2)) }, "A494DC6C32A1CEC57CE2343846C1FEA3CC1BA360")
	register("block", func(c *nativeCtx) { c.blockCopy(75, 300, 2400) },
		"EF78DA983F119F2B9CC9911836AC09DCBD855592",
		"674C88AE8D38EC510159CD09D1D58E75E64EABA9")
	register("block", func(c *nativeCtx) { c.blockCopy(12, 48, 2400) }, "9721452713208958DEE71DA51F85540180359028")
	register("block", func(c *nativeCtx) { c.blockCopy(90, 480, 3840) }, "C4839FCEF4CF13538D043A595B66E1D7B9B04E21")
	register("block", func(c *nativeCtx) { c.blockCopy(75, 300, c.arg(2)) },
		"0D838E63CAFB1E7CC81D190CFCDE10611E8598BA",
		"B196C3BFA5281E1934E8752151BE07DFDE20AF69")
	register("block", func(c *nativeCtx) { c.blockCopy(51, 204, c.arg(2)) }, "55594B73A6BDA2852130E5763B8C69E06EC7BC9D")
	register("block", func(c *nativeCtx) { c.blockCopy(81, 324, 2400) }, "4E7D6A0A1EDD1FD3B82FE588F4F371B81A827300")
	register("block", func(c *nativeCtx) { c.blockCopy(66, 264, 2400) }, "B6F4305863648A5E2CC2901936ED6078BF8DBA08")
	register("block", func(c *nativeCtx) { c.blockCopy(102, 408, 2400) }, "A9829E768957DE9E907D5A6B656861E447440BB8")
	register("block", func(c *nativeCtx) { c.blockCopy(60, 240, 2400) }, "6C8C43BDDF962656DC28958EB629C68B790BD120")
	register("block", func(c *nativeCtx) { c.blockCopy(90, 360, 3072) }, "5B0447E7704CAD39460875AE8F34A99177FBF2EF")
	register("block", func(c *nativeCtx) { c.blockCopy(60, 240, c.arg(2)) }, "BEEA1D31822C5C23C3EACC3DBE9424F89897724B")
	register("block", func(c *nativeCtx) { c.blockCopy(174, 696, 2400) }, "D8A858C959C1C8906AF1F02A9BF4F2B2AC6940E4")
	register("block", func(c *nativeCtx) { c.blockCopy(130, 696, 3840) }, "D9795CF83BFC96E0F066C4BFA6DF8DA484186E3D")
	register("block", func(c *nativeCtx) { c.blockCopy(75, 396, 3840) }, "8477782400863E751B269B913DC8D4319F6F5BDF")
	register("block", func(c *nativeCtx) { c.blockCopy(75, 396, c.arg(2)) }, "1253D6DD445B3CE501A06A6ED7C8F50CC32F44BF")
	register("block", func(c *nativeCtx) { c.blockCopy(51, 204, 2400) }, "1249F52FDF84986E2917C68EBA9DC210A93F1B1C")
	register("block", func(c *nativeCtx) { c.blockCopy(128, 684, 3840) }, "796FFAA089B4BBA15CDDB190D35F8529B95949A7")
	register("block", func(c *nativeCtx) { c.blockCopy(128, 681, 3840) }, "EC35C823FB602E8AA31C44D28AE1C1FD15808C7B")
	register("block", func(c *nativeCtx) { c.blockCopy(108, 576, c.arg(2)) }, "1A6A7DF7ED1D7E7ADA9CBD9D73D5BCD182FBD18A")
	register("block", func(c *nativeCtx) { c.blockCopy(63, 252, 2400) }, "D67830C1D9986B4B4F9D222727844E17DD9FA26F")
	register("block", func(c *nativeCtx) { c.blockCopy(56, 228, 2400) }, "2B2980447A2FE263CC8F761EF89A62EEEAD146AA")
	register("block", func(c *nativeCtx) { c.blockCopy(84, 336, 2400) }, "EF8538B90F657DAD13AEF88D5B0A5E96B381C00A")
	register("block", func(c *nativeCtx) { c.blockCopy(120, 480, 2400) }, "CCB25767FDC61D58E6DF8CCFAF6F3DC307507A6E")
	register("block", func(c *nativeCtx) { c.blockCopy(113, 600, c.arg(2)) }, "18B40ED593BA0D8694F9D9AC84B0447B111C1E90")
	register("block", func(c *nativeCtx) { c.blockCopy(135, 540, 2400) }, "1D24D30FA945DE31800DBFF3BD65302D927C5BF3")

	// Dword XORs with a byte key in every byte.
	register("xor dwords", func(c *nativeCtx) { c.xorDwords() },
		"304020D68894542344EA2C8F8D67586EF480BE6F",
		"EC6DD9EC7E160D8BA47F26DB38B9A688C63951ED",
		"1C6C23B7891138CF24BA9870804BA7213B69A774")

	// Enlarging.
	register("enlarge x2", func(c *nativeCtx) { c.enlargeWhole(2, 960, 540, 0, 0) }, "1A0CA904E74263F80CC1A2BBAC2E6AF86C1C838C")
	register("enlarge x3", func(c *nativeCtx) { c.enlargeWhole(3, 640, 360, 0, 0) }, "F96B154D20F92ABAA59589044921B28E7DADBAE9")
	register("enlarge x4", func(c *nativeCtx) { c.enlargeWhole(4, 480, 270, 0, 0) }, "5D890BED7B136019B7D8848E93992501D2519721")
	register("enlarge 3:2", func(c *nativeCtx) { c.enlargeThreeHalves(640, 360, 0, 0) }, "11726E4688DF316677B49171683930D9ED17D545")
	register("enlarge x2", func(c *nativeCtx) { c.enlargeWhole(2, 800, 450, 0, 0) }, "4D34AEE67A84463DE527AA823BF6703BAFC5F16E")
	register("enlarge x4", func(c *nativeCtx) { c.enlargeWhole(4, 400, 225, 0, 0) }, "EBAD70D00F39BA77E3B4272838E6A6DF725D5EE5")
	register("enlarge x3", func(c *nativeCtx) { c.enlargeWhole(3, 532, 300, 4, 16) }, "45C0801C7C075557BECA31CE724D5A3899BA3671")
	register("enlarge 3:2", func(c *nativeCtx) { c.enlargeThreeHalves(533, 300, 2, 4) }, "6E629A2EDD2C4A7A623FDAA306E08BCDDB859BE9")

	// 24-bit to 32-bit.
	register("24 to 32 bits", func(c *nativeCtx) { c.to32Bits(233, 131) }, "2034E898B55E6D1D2BA78066F7C3EECB13900E83")
	register("24 to 32 bits", func(c *nativeCtx) { c.to32Bits(232, 174) }, "BB68DCB924B8DB5AEF56E5452A05737BD1DF9BFA")
	register("24 to 32 bits", func(c *nativeCtx) { c.to32Bits(750, 420) }, "4E7AFE31B6653D60E34B305DB2A5E68023317F69")
	register("24 to 32 bits", func(c *nativeCtx) { c.to32Bits(238, 133) }, "62C3E0DAEA9FBD9D4945C17A3F12DBC00A96F7FA")
	register("24 to 32 bits", func(c *nativeCtx) { c.to32Bits(228, 171) }, "1584AA75FAEC7B2EC1DF81043D8F455F30423D21")
	register("24 to 32 bits", func(c *nativeCtx) { c.to32Bits(856, 482) }, "044D48B9A8BDED69F0BBBBB73EE8C5A6A76C9592")

	// First-byte samples / masks.
	register("mask44", func(c *nativeCtx) { c.samples(44, 4800) }, "0CE30104B494F4C8DAC2285DDD309A45CA43381C")
	register("mask28", func(c *nativeCtx) { c.samples(28, 3840) }, "B0BB28FCE0DED80456A7AC465F671A3E703C7897")
	register("mask24", func(c *nativeCtx) { c.samples(24, 3840) }, "B16300E32869D8C30FCC3BDD27211F7E9544C677")
	register("mask45", func(c *nativeCtx) { c.samples(45, 4800) }, "84BAB7E3B467E7FF146EE14A147E96ABF7740FA0")
	register("samples25", func(c *nativeCtx) { c.samples(25, 3840) }, "36FEBAB2B4673E7C14FF5B69625F879475C6F6AE")
	register("samples26", func(c *nativeCtx) { c.samples(26, 3840) }, "06344B77ECB765B91AC2094D95D2976F0E228EE7")
	register("mask", func(c *nativeCtx) { c.mask(int32(uint8(uint32(c.arg(2)))), 3840) }, "0A844E6B45D4675A2CDE5BA1EA49CCAA0A3AB48B")
	register("mask 1920", func(c *nativeCtx) { c.mask(int32(uint8(uint32(c.arg(2)))), 5760) }, "CDBE0CBE1850ACA2AC91138D33EEED4284359AE3")
	register("mask byte 0", func(c *nativeCtx) { c.maskByte0() }, "B830BE90B783CA51533E8B9E1E52F05F6CBCB9C5")
	register("mask 22 x 22", func(c *nativeCtx) { c.mask22() }, "697ECC2DF28991A03AF2B0849DD0BB1CFEC99854")

	// Clear frame, first-byte scaling, inverted copies, invert dwords.
	register("clear frame", func(c *nativeCtx) { c.clearFrame() }, "37DC5CFF62785C36A6B9C66344AB58AAE8861E43")
	register("scale first bytes", func(c *nativeCtx) { c.scaleFirstBytes() }, "0DD98CFE48694D28F52A04E8BE4C8E5B2A312B50")
	register("copy inverted", func(c *nativeCtx) { c.copyInverted() }, "2E87AFFFFF1105B79D31E2277BFF3CB1DA38B2E8")
	register("invert dwords", func(c *nativeCtx) { c.invertDwords() },
		"F79705977D2B17A02E3A733E04EF5BA87A031A92",
		"C4E79AD74DF00F25B64339C72CF808E9E7627276")

	// Xor streams with fixed dword counts.
	register("xor stream", func(c *nativeCtx) { c.xorStream(0xD9F44) }, "B4937B7F8A71BA951426F3E44AC8D0ED313E669A")
	register("xor stream", func(c *nativeCtx) { c.xorStream(0x1A7518) }, "9598BC877F66A2208AD03940D710BD0620B464F4")
	register("xor stream", func(c *nativeCtx) { c.xorStream(0x141C20) }, "A470F7A6AA684E2AF9F1EBF445D60C63C4269657")
	register("xor stream", func(c *nativeCtx) { c.xorStream(0x69BE0) }, "6CDD92F21FABE3FBF5353F8D5A210AED96E9EF86")
	register("xor stream", func(c *nativeCtx) { c.xorStream(0x6089C) }, "1EB7C3A5BABAEC65C179ACD912C8032A77D690BC")
	register("xor stream", func(c *nativeCtx) { c.xorStream(0x2D8D22) }, "6D73D03AEC9CD8D6477AC066F39353EBD70D722E")
	register("xor stream", func(c *nativeCtx) { c.xorStream(0xFCE40) }, "5001DBCBDC99A57EE01BE17BA747BD536327C00A")
	register("xor stream", func(c *nativeCtx) { c.xorStream(0x718FC) }, "D3F10A5331FAED973E0D5C4ADBC0C17AC61C85D8")
	register("xor stream", func(c *nativeCtx) { c.xorStream(0xB4456) }, "58F7EC0154230F9EE4D7824F55E494E5FC977CCD")
	register("xor stream", func(c *nativeCtx) { c.xorStream(0xA6124) }, "5A0F18D1D20B4C9ADBD9C1FB5192362A4710377A")
	register("xor stream", func(c *nativeCtx) { c.xorStream(0x6C7E0) }, "BDD786F14B5585729034ECF5BFA499AD594E9AF8")
	register("xor stream", func(c *nativeCtx) { c.xorStream(0x6B400) }, "2C78CF811E6E950792D2AA44E958A75DD65EBB93")
	register("xor stream", func(c *nativeCtx) { c.xorStream(0x4CE78) }, "4C38545AC2151CB0A0C981EC41A7EEC62F895793")
	register("xor stream", func(c *nativeCtx) { c.xorStream(0xB2F16) }, "C54F6F14AF68AE34764F162415D5F0D324C8360F")
	register("xor stream", func(c *nativeCtx) { c.xorStream(0x9FBC1) }, "7E0BA6EEEB744EEAF69E579C4C45FF831568F2C6")
	register("xor stream", func(c *nativeCtx) { c.xorStream(0x47608) }, "CAD72142EE78EF317432BBC20C929C2031BF0311")
	register("xor stream", func(c *nativeCtx) { c.xorStream(0x4DE78) }, "64696516F3693E1FEDD951127715230A195065B6")

	// Text and strings.
	register("text width", func(c *nativeCtx) { c.textWidth(c.arg(4)) }, "6257404FB455FA61F6AEEC6B7E158251BF6C0B06")
	register("text width", func(c *nativeCtx) { c.textWidth(0x24) }, "5B6AFC75F46CBDFF8B9C53955F1445FBF6C4B8B1")
	register("text width 34", func(c *nativeCtx) { c.textWidth(0x22) }, "1F28134971F3C9966E2AA8BCC5D672B3034AAE0D")
	register("wcsindex", func(c *nativeCtx) { c.wcsIndexL() },
		"974E8152ACDBC5F4413632178D75F40431C4A296",
		"D9C263218CAF74B4CC2C4D3B24E32216D31F01FC")
	register("wcsindex", func(c *nativeCtx) { c.wcsIndexF() },
		"625BEDD645CDC8948BCDADC78515BD3D979A5D1A",
		"D8162510516400B08E35C7772F9CDAACC826BE5C")
	register("strindex", func(c *nativeCtx) { c.strIndexF() },
		"1BA6C16D9E3B19F01F3582BE297FFA7A675F3603",
		"FC6BD4250CAC523AB50FF78AAA7D8E8EBDD925B4")
	register("strrchr", func(c *nativeCtx) { c.strrchr() }, "B15B347864344219C0D7C41EFA26FB360D393ED8")
	register("strnicmp", func(c *nativeCtx) { c.strnicmp() },
		"2D36B031F4C93E1FD11A2474378A26F53A9CB62A",
		"DAB4F2DE807F4120AB0D07F77C7F4C686804200D")
	register("fullwidth", func(c *nativeCtx) { c.fullwidth() }, "B32EF050EF5EBAAAD4944D5CA7C0946711407AFA")
	register("escape copy", func(c *nativeCtx) { c.escapeCopy() }, "49414E55EAE3AB94EC8890F0BBE7D67BB8039798")
	register("find mark", func(c *nativeCtx) { c.findMark() }, "B9C872F614C7912A386590D67B7FFBA75C4AF240")
	register("skip double bytes", func(c *nativeCtx) { c.skipDoubleBytes() }, "76C5891E51AA8562C14754D009A15228C3B0964E")
	register("space 8740", func(c *nativeCtx) { c.space8740() }, "4C42D9E01CAAD99B51CB398660F6EDF9DCC2FE21")
	register("memcmp", func(c *nativeCtx) { c.memcmp() }, "8FB1D89A2807A081E0BB98462D2D0323A39C10E3")

	// Dword-level operations.
	register("not", func(c *nativeCtx) { c.notBytes() },
		"8EE6D4D8C30D61F6379F0F7FA42BAB648AE0483E",
		"0CF868D5FF21E737808C7235BF0D164BFDE48B4F",
		"516F6F4090493362A1590006FF9F3031DFFC9346",
		"039192F71200D43AF29A5F5AE0682CCAC4317F2C",
		"7B2B7B77BACDED981FFB2FEBE08F68CBFB09DB09",
		"CD4D7E16634D0824BA915D35DFE8555BC0971D1B",
		"F09D5672C0E378DB7DEAB4703FE65D4FB6983E76")
	register("invert32", func(c *nativeCtx) { c.invert32() },
		"4158148EFBFBC3AA4CE88FF4D6D5D2B9C5707615",
		"8DC1060C677A722C3CACF4865B7E506824EB7942",
		"863B772CB1F64D67213C7F27F74AEEC6471CBD3A",
		"98CFC5C0D6A29A93EC9E2A728E0017AEE4027AE1",
		"459983DF2974D9D4EE797EEC75AAC21D02DC41C9",
		"13C8A2EA74D9219B5D33A3F1C2B47AE8D9B9B8FA")
	register("xor32", func(c *nativeCtx) { c.xor32() },
		"EB59CB1AF7084D666150A58C5866638D49AAC562",
		"BD87E97A68BDF28ECD10B4E3EBDBD6799D5A0F1D",
		"997E3DD49B9B61739720F69D2E180ADAC4C9D884",
		"D299BA54CDEF926F62CDC0733BC018D56CDA54D5",
		"683B763EC4CA9666F13D288DF45400CB2F498B4E",
		"D7BB0B77AF051FEA644DBDCBAB9E624522D31AF8",
		"1FD120C0ED9408FF1CFA70D8D389AE41A6C97FD9",
		"0AFC04E0141EBB21410CD23BEFECF1869702A705",
		"17C12A8F901EFC316D09685A7A84F78F067502D2",
		"4DCD44C703951F8B10388CCB125A577E7A167FAF",
		"91D56BCF5E3B51B1ECDF5A60CA2B86C6C0D92444")
	register("add32", func(c *nativeCtx) { c.addDwords(c.arg(2)) }, "462BA655CE37918B692B5286D22DB1C995B10E25")
	register("sub32", func(c *nativeCtx) {
		c.addDwords(int32(uint32(0) - uint32(c.arg(2))))
	}, "6ADF303C50268109E441608629A5D7E07752E4D0")
	register("checksum", func(c *nativeCtx) { c.checksum() }, "639ACC96A94246D7D1420B3161F2E864AC311BA5")

	// Copy and swap.
	register("copy32", func(c *nativeCtx) { c.copy32() },
		"6E76FCA4FA78FA7B47C9153B7BFEEA95FF609582",
		"6F192CD4BA3ACAB3A5F79FE84D6B6CA9A08E6C36",
		"DD1DC413DD640E00D9D3C42B9FA6555C7A663AB8",
		"992F9776E50F5FBD5AB6733AD893836B4C13458E")
	register("copy 856x482", func(c *nativeCtx) { c.copy856() }, "8E6C33413435C5ACB0FE26A1264354E76D077DA0")
	register("swap", func(c *nativeCtx) { c.swap() }, "341D72D8264C3FAF28CF53828124786719214DCB")

	// The montage table.
	register("montage upper", func(c *nativeCtx) { c.montageUpper() }, "8248DF0D0FB0946C946217CF79FDE27AA4B3F55A")
	register("montage find", func(c *nativeCtx) { c.montageFind() }, "D2DBBF7D7496763A3E96AC2A084D0A60D32C885D")

	// Pixel loops that are not zooms or blends.
	register("mix two", func(c *nativeCtx) { c.mixTwo() }, "9C8566BF089AE3AB9F1DE17F5F127B29EAE11E0D")
	register("sepia", func(c *nativeCtx) { c.sepia(false) },
		"B9D719E48EB9DD041EA49683ADA8C7F1602FB1FC",
		"649843201017621317B4493924B9AF51F5FDD445")
	register("sepia", func(c *nativeCtx) { c.sepia(true) }, "C49F893EBD8503C88B65BBE87E5BCC02D480EEB5")
	register("grid24", func(c *nativeCtx) { c.grid24() }, "3C9B3E8E7988F44096B2457F84A86AFF262E6292")
	register("red line", func(c *nativeCtx) { c.redLine() }, "1EEB84D9E6B71BC4228F261804601A0DE7CC824A")
	register("palette8 2x", func(c *nativeCtx) { c.palette8() }, "72818DF69CF3389A6BAA8E985D969B1B0B969B1E")
	register("move16", func(c *nativeCtx) { c.move16() },
		"1AFA154B046DABF3E9E3ECE7BCD4562FCCFE18D5",
		"1334F00910E6058676ED3C1D5B6CA7CB30C90737")
	register("grey 400x300", func(c *nativeCtx) { c.grey400x300() }, "700B6D61EFA1B749640268CFDD48907F02D7B86F")
	register("bgr to 32", func(c *nativeCtx) { c.bgrTo32() }, "A0298E9169EFB1ED73FB780ABAB186C3C879C91B")
	register("32 to bgr", func(c *nativeCtx) { c.bgrFrom32() }, "BF29AD3A71C286A4A98B9FBCE1752CCFA4A5FB6B")
	register("saturation", func(c *nativeCtx) { c.saturation(0xA72) }, "ED8F3CADF6C30D98C2133F56F7209213D4423519")
	register("saturation", func(c *nativeCtx) { c.saturation(0xA6D) }, "08CDE22C44BB4C9077EFF9DF15685E56D14C49E4")
	register("saturation", func(c *nativeCtx) { c.saturationSorcery() }, "3897C1B201D06481C10CFBDD3B60B45DFCF84934")

	// S25 picture helpers.
	register("unrelocate s25", func(c *nativeCtx) { c.unrelocateS25() }, "FC46690390954614B7823E737C55531ED3C6017B")
	register("blank s25", func(c *nativeCtx) { c.blankS25(true) }, "DE3A498EFE2D198ACE0A0AA10C6CD571E986461A")
	register("blank s25", func(c *nativeCtx) { c.blankS25(false) }, "C0A25921BDF8B7EF6B50997CB9E7D82673808205")

	// Records and 32x32 counts.
	register("match records", func(c *nativeCtx) { c.matchRecords() }, "97B65886703D8A12CE27C061A3EEFBD607A1C556")
	register("count 32x32", func(c *nativeCtx) { c.count32(5760) }, "865BD2B3A91252B3DE759CEDB32B5D7BAC091417")
	register("count 32x32", func(c *nativeCtx) { c.count32(3840) }, "95504B1B7498BA815BAA8D51A1C93CB297717C8B")

	// Rule wipes (360,000 and 230,400 pixels).
	register("rule wipe", func(c *nativeCtx) { c.ruleWipe(360000) },
		"5A3FAD758A876FE96A7F5B31B97E9D27CEF8C1D4",
		"0493BD7B4F8D747B0470A7B98BCF1DF1F15FB3DE")
	register("rule wipe", func(c *nativeCtx) { c.ruleWipe(230400) },
		"CA6F1073A660B138FD4FF36D3D5EDA9DB3200DCE",
		"BBC24CD1D8B58992AE0B3CEF80633F1A5A1E1D5C")
}
