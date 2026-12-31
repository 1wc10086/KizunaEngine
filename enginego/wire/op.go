package wire

const (
	OpOpen      uint16 = 1
	OpInfo      uint16 = 2
	OpStart     uint16 = 3
	OpRun       uint16 = 4
	OpAdvance   uint16 = 5
	OpChoose    uint16 = 6
	OpPointer   uint16 = 7
	OpCompose   uint16 = 8
	OpScenes    uint16 = 9
	OpSlots     uint16 = 10
	OpSave      uint16 = 11
	OpLoad      uint16 = 12
	OpAssetSize uint16 = 13
	OpReadAsset uint16 = 14
	OpAudio     uint16 = 15
	OpText      uint16 = 16
	OpChoices   uint16 = 17
	OpState     uint16 = 18
	OpTextList  uint16 = 19
	OpLastError uint16 = 20
	OpBrands    uint16 = 21
	OpDetect    uint16 = 22
)

const (
	OpScan          uint16 = 23
	OpSubmitName    uint16 = 24
	OpAudioDone     uint16 = 25
	OpMapButtons    uint16 = 26
	OpMapMask       uint16 = 27
	OpSelectItems   uint16 = 28
	OpSelectFrame   uint16 = 29
	OpComposeImages uint16 = 30
	OpSetPreview    uint16 = 31
	OpSlotPreview   uint16 = 32
	OpCgCatalog     uint16 = 33
	OpSetOption     uint16 = 34
	OpKey           uint16 = 35
	OpWheel         uint16 = 36
	// OpFrame 是"一次 RPC 取齐"：step + text + state + audio 事件列表一起返回。
	// 宿主每次 _sync 原本要 4~6 个 RPC（每个都是一次 isolate 往返 + handle.mu），
	// 合并后只剩一次。字段号全部复用旧 op 的字段号（step=f10，text=f30/f31/f32，
	// state=f35..f79，audio 列表=f26），旧 op 保留，Dart 侧用同一套读法。
	OpFrame uint16 = 37
	// OpTitleMenu 取主界面菜单项；OpTitleSelect 回传玩家点了哪一项。
	// 主界面是"引擎驱动、宿主绘制"的界面，必须有两个方向：宿主问布局、宿主报点击。
	OpTitleMenu   uint16 = 38
	OpTitleSelect uint16 = 39
	// OpMovie 取当前待播影片的绝对路径 + 序号，供宿主用 fvp 解码；
	// OpMovieDone 在播完后通知引擎继续脚本。
	OpMovie     uint16 = 40
	OpMovieDone uint16 = 41
	// OpSubmitYesNo 回答 emon 的 GetYesNoMessage（1/0）。
	OpSubmitYesNo uint16 = 42
	// OpPromptDialog 取 prompt 对话框快照（emon 引擎自绘的 GetYesNoMessage/GetStringMessage）：
	// Active=false 时宿主回落到旧 NameDialog；Active=true 时直接按其按钮热区走 Pointer。
	OpPromptDialog uint16 = 43
	// OpPromptText 把 IME 当前编辑文字交给引擎渲染输入框（宿主 0 帧重绘走 OpCompose）。
	OpPromptText uint16 = 44
	// OpDrawList 取 GPU 合成清单（图层/纹理/几何描述，不含像素）。
	//
	// 为什么单独开一条 op 而不是复用 OpCompose：清单路径完全不需要宿主提供
	// 位图缓冲，复用 Compose 的 dst 参数会强迫宿主继续分配 3.7MB 缓冲，
	// 正好抵消这条路径的全部收益。宿主按响应里的 Unsupported 字段决定
	// 本帧是否退回 OpCompose。
	OpDrawList uint16 = 45
	// OpBakeTexture 取**一张**纹理的像素，直接写进宿主给的缓冲（零拷贝）。
	//
	// 为什么不用 OpDrawList 内联传像素：首帧要推十几张纹理（实测 11.9MB），
	// 一次性塞进 RPC 响应会跨 isolate 拷 12MB 并在 UI 线程停顿。改成
	// "清单只说有哪些纹理，像素按需逐张写进宿主缓冲"之后：
	//   - 单次消息只有几十字节；
	//   - 像素直接从 Go 的内存写进 Dart 的 C 缓冲，一次 syscall 级拷贝；
	//   - 宿主可以按帧分摊（每帧取 1–2 张），UI 线程不再被大消息卡住。
	//
	// 请求：f20 texID(u32) / f15 dst 指针 / f16 缓冲字节数
	// 响应：f25 written(u32) / f26 w / f27 h / f28 rev
	OpBakeTexture uint16 = 46
	// OpPlaybackFrame samples one YU-RIS display tick, with optional input,
	// state and draw list in the same transaction. Old hosts keep using Run.
	OpPlaybackFrame uint16 = 47
	OpPromptButton  uint16 = 48 // Submit a host-drawn modal button.
	OpMoviePixels   uint16 = 49 // Decoded RGBA frame in a caller-owned buffer.
	OpCheckpoint    uint16 = 50 // Flush settings at the host lifecycle boundary.
	// OpPanelCommand 操作引擎自绘面板（请求 f57 action：1 开历史、2 关面板、3 返回导航；
	// 响应 f1=consumed、 f10=step）。独立于 OpKey，因为 classic 的滚轮/键盘并不等价于
	// 宿主工具栏的历史与返回语义，且非 classic 引擎没有同名方法时返回空响应即可兼容。
	OpPanelCommand  uint16 = 51
)

// Playback fields are shared with the optional capability in OpOpen. A list
// may omit its geometry only if the host acknowledges a published signature.
const (
	FieldRasterFrames            uint16 = 189 // OpOpen response: batched raster tick
	FieldPlaybackFrames          uint16 = 139 // OpOpen response; absent on older libraries
	FieldRetainedListSig         uint16 = 140 // OpDrawList/OpPlaybackFrame request
	FieldListRetained            uint16 = 141 // OpDrawList/OpPlaybackFrame response
	FieldTextPresentationPending uint16 = 143 // OpPlaybackFrame response: fast reveal deferred
	FieldPlaybackPauseMS         uint16 = 144 // OpPlaybackFrame ReleaseAll request
	FieldPlaybackMenuOwnsPointer uint16 = 166 // OpPlaybackFrame response
	FieldNativeCursorHidden      uint16 = 164 // OpPlaybackFrame response
	FieldPlaybackSurfaceMovies   uint16 = 147
	FieldSaveAudioPositions      uint16 = 148 // OpSave request
	FieldAudioSerial             uint16 = 149 // audio event, OpSave and OpAudioDone
	FieldAudioPaused             uint16 = 118
	FieldPlaybackMovie           uint16 = 146 // OpPlaybackFrame response, present even when stopped
)

// Audio event extensions (additive; fields live inside the f26 subitems, so
// they cannot collide with the top-level fields above). Absence keeps the
// legacy whole-file loop / instant gain / rate 1.0 behaviour.
const (
	FieldAudioLoopStartMS uint16 = 150
	FieldAudioLoopEndMS   uint16 = 151
	FieldAudioFadeInMS    uint16 = 152
	FieldAudioRate        uint16 = 153 // f64 playback rate; absent = 1.0
)

// Optional OpOpen fields for the Go YU-RIS launcher. Other engines ignore them.
const (
	FieldYurisPatch      uint16 = 135
	FieldYurisFontFamily uint16 = 136
	FieldYurisInitialFPS uint16 = 137
)

const (
	StatusOK         uint16 = 0
	StatusError      uint16 = 1
	StatusNotFound   uint16 = 2
	StatusBadRequest uint16 = 3
)
