class KzOp {
  static const int open = 1;
  static const int info = 2;
  static const int start = 3;
  static const int run = 4;
  static const int advance = 5;
  static const int choose = 6;
  static const int pointer = 7;
  static const int compose = 8;
  static const int scenes = 9;
  static const int slots = 10;
  static const int save = 11;
  static const int load = 12;
  static const int assetSize = 13;
  static const int readAsset = 14;
  static const int audio = 15;
  static const int text = 16;
  static const int choices = 17;
  static const int state = 18;
  static const int textList = 19;
  static const int lastError = 20;
  static const int brands = 21;
  static const int detect = 22;
  static const int scan = 23;
  static const int submitName = 24;
  static const int audioDone = 25;
  static const int mapButtons = 26;
  static const int mapMask = 27;
  static const int selectItems = 28;
  static const int selectFrame = 29;
  static const int composeImages = 30;
  static const int setPreview = 31;
  static const int slotPreview = 32;
  static const int cgCatalog = 33;
  static const int setOption = 34;
  static const int key = 35;
  static const int wheel = 36;
  // OpFrame：一次 RPC 取齐 step/text/state/audio（字段号复用既有 op，见 engine_bridge.frame()）。
  static const int frame = 37;
  // 主界面（标题菜单）：引擎给布局，宿主回点击。
  static const int titleMenu = 38;
  static const int titleSelect = 39;
  // 影片：引擎给路径，宿主用 fvp 播完后回调。
  static const int movie = 40;
  static const int movieDone = 41;
  // 回答 GetYesNoMessage（是/否），与 submitName 分开，避免把回答写成字符串。
  static const int submitYesNo = 42;
  // prompt 对话框快照（emon 的 GetYesNoMessage/GetStringMessage 由引擎自绘）：
  // Active=是否挂起，YesNo=询问还是文字输入，Title/Prompt/Edit=文案，
  // 另有按钮热区列表（f97）供宿主把点击落回引擎。
  static const int promptDialog = 43;
  // 引擎自绘 prompt 输入框的文字同步（透明 IME 层用）。
  static const int promptText = 44;
  /// 取 GPU 合成清单（图层/纹理/几何描述，不含整屏像素）。
  ///
  /// 与 compose 的分工：compose 返回一张 CPU 合成好的整屏位图（其它品牌与
  /// "清单不支持"的帧用）；drawList 只给"画什么"，屏幕合成交给 Impeller。
  /// 旧库不认识这条 op 时返回空响应体，宿主据此永久退回位图路径。
  static const int drawList = 45;

  /// 取一张纹理的像素（零拷贝写进宿主给的缓冲）。
  ///
  /// 请求 f20=texID / f15=dst 指针 / f16=缓冲字节数；
  /// 响应 f25=written / f26=w / f27=h / f28=rev / f29=未就绪。
  static const int bakeTexture = 46;

  /// 一次显示采样中的输入、逻辑步、可选状态及绘制清单。
  static const int playbackFrame = 47;
  static const int promptButton = 48;
  static const int moviePixels = 49;
  static const int checkpoint = 50;

  /// 引擎自绘面板控制（1=打开历史，2=关闭面板，3=系统返回分层导航）。
  /// 请求 f57=u32 action；响应 f1=bool consumed、f10=EngineStep。
  static const int panelCommand = 51;
}

abstract final class KzDrawListCapability {
  static const int transitionPsc = 1 << 0;
  static const int solidRects = 1 << 1;
  static const int uploadTiles = 1 << 2;
  static const int affineLayers = 1 << 3;
  static const int siglusMask = 1 << 4;
  static const int siglusBlend = 1 << 5;
}

class KzPlaybackInput {
  static const int none = 0;
  static const int pointer = 1;
  static const int key = 2;
  static const int wheel = 3;
  static const int advance = 4;
  static const int releaseAll = 5;
}

class KzStatus {
  static const int ok = 0;
  static const int error = 1;
  static const int notFound = 2;
  static const int badRequest = 3;
}

class KzStep {
  static const int cont = 0;
  static const int awaitInput = 1;
  static const int awaitChoice = 2;
  static const int awaitSelect = 3;
  static const int wait = 4;
  static const int finished = 5;
  static const int faulted = 6;
  static const int awaitName = 7;
  // awaitTitle：停在主界面（标题菜单），等宿主回传点击。
  static const int awaitTitle = 8;
  // awaitMovie：脚本在等影片播完，宿主用 fvp 播完再调 movieDone。
  static const int awaitMovie = 9;
}

class KzPointer {
  static const int move = 0;
  static const int press = 1;
  static const int release = 2;
  static const int tap = 3;
  static const int rightClick = 4;
  static const int cancelMapSelect = 5;
  // drag：触屏纵向拖动（引擎坐标）。只滚动当前打开的系统界面（回想/BGV），
  // 绝不能推进对白——宿主靠这一点区分"滑动"与"点击"。
  static const int drag = 6;
  // Drop a held Siglus pointer after OS cancellation; do not decide.
  static const int cancelPress = 7;
}

class KzAudioKind {
  static const int bgm = 0;
  static const int se = 1;
  static const int voice = 2;
  static const int stopBgm = 3;
  static const int stopVoice = 4;
  static const int stopSe = 5;
  static const int voiceSequence = 6;
  // volume：带 channel 时是"该通道的绝对混合增益"（引擎已把曲目/主音量乘进来），
  // 不带 channel 时是全局音乐衰减（Go 引擎旧行为）。krkr 的 BGM 淡入淡出、
  // 设置里的音量滑杆都靠它落到实际播放器上。
  static const int volume = 7;
  static const int fadeOut = 8;
  static const int stopAll = 9;
  // pause / resume：引擎侧 WaveSoundBuffer 的 paused，暂停的是解码而不是清掉
  // 缓冲区，恢复后从原位继续。只有 krkr 内核会发这两个 kind。
  static const int pause = 10;
  static const int resume = 11;
  static const int loopMode = 12;
  // The scalar field carries a signed stereo position for this event alone.
  static const int pan = 13;
}

class KzOption {
  static const int showMessageFrame = 0;
  // 宿主跳过状态：引擎据此绘制原版 SKIPPING 覆盖条，并把
  // SkipModeFlag 的跳过位写进脚本变量（AUTO/SKIP/既読 图标由脚本读它）。
  static const int skipOverlay = 1;
  // 宿主 AUTO 状态：emon 用它维护 SkipModeFlag 的 0x04 位，
  // 让对话框上的 AUTO 图标由原脚本自己显示/隐藏。
  static const int autoMode = 2;
  static const int closeBacklog = 3;
}

class KzField {
  static const int f1 = 1;
  static const int f2 = 2;
  static const int f3 = 3;
  static const int f4 = 4;
  static const int f5 = 5;
  static const int f6 = 6;
  static const int f7 = 7;
  static const int f8 = 8;
  static const int f9 = 9;
  static const int f10 = 10;
  static const int f11 = 11;
  static const int f12 = 12;
  static const int f13 = 13;
  static const int f14 = 14;
  static const int f15 = 15;
  static const int f16 = 16;
  static const int f17 = 17;
  static const int f18 = 18;
  static const int f19 = 19;
  static const int f20 = 20;
  static const int f21 = 21;
  static const int f22 = 22;
  static const int f24 = 24;
  static const int f25 = 25;
  static const int f26 = 26;
  static const int f27 = 27;
  static const int f28 = 28;
  static const int f29 = 29;
  static const int f30 = 30;
  static const int f31 = 31;
  static const int f32 = 32;
  static const int f33 = 33;
  static const int f34 = 34;
  static const int f35 = 35;
  static const int f36 = 36;
  static const int f37 = 37;
  static const int f38 = 38;
  static const int f39 = 39;
  static const int f40 = 40;
  static const int f41 = 41;
  static const int f42 = 42;
  static const int f44 = 44;
  static const int f45 = 45;
  static const int f46 = 46;
  static const int f47 = 47;
  static const int f48 = 48;
  static const int f49 = 49;
  static const int f51 = 51;
  static const int f52 = 52;
  static const int f53 = 53;
  static const int f54 = 54;
  static const int f56 = 56;
  static const int f57 = 57;
  static const int f58 = 58;
  static const int f59 = 59;
  static const int f60 = 60;
  static const int f61 = 61;
  static const int f62 = 62;
  static const int f63 = 63;
  static const int f64 = 64;
  static const int f65 = 65;
  static const int f66 = 66;
  static const int f67 = 67;
  static const int f68 = 68;
  static const int f69 = 69;
  static const int f70 = 70;
  static const int f71 = 71;
  static const int f72 = 72;
  static const int f73 = 73;
  static const int f74 = 74;
  static const int f75 = 75;
  static const int f76 = 76;
  static const int f77 = 77;
  static const int f78 = 78;
  static const int f79 = 79;
  static const int f80 = 80;
  static const int f81 = 81;
  static const int f82 = 82;
  static const int f83 = 83;
  static const int f84 = 84;
  static const int f85 = 85;
  static const int f86 = 86;
  // f87：鉴赏条目（CG 变体 / 场景）是否已解锁。
  // CG 与场景共用同一个字段号：语义都是"这一项在鉴赏里是否可见"，
  // 宿主用同一个读法，不必为两者各记一个编号。
  static const int f87 = 87;
  // f88..f91：宿主自动推进/跳过策略。MessageUnread 是"当前句在显示前未读"，
  // 其余三项直接来自引擎设置；放在同一组里读取，避免跨帧不一致。
  static const int f88 = 88;
  static const int f89 = 89;
  static const int f90 = 90;
  static const int f91 = 91;
  static const int f92 = 92;
  // f93..f102：prompt 对话框（OpPromptDialog=43）的字段，与 enginego
  // capi.go 的 dispatchPromptDialog 一一对应。宿主用它把引擎自绘的
  // GetYesNoMessage / GetStringMessage 按钮热区落回 pointer 事件。
  static const int promptTitle = 93;
  static const int promptMessage = 94;
  static const int promptEdit = 95;
  static const int promptButtonCount = 96;
  static const int promptButtons = 97;
  static const int promptButtonId = 98;
  static const int promptButtonWidth = 99;
  static const int promptButtonHeight = 100;
  static const int promptHeading = 101;
  static const int promptButtonLabel = 102;
  static const int promptMaxLength = 132;
  static const int promptDefaultButton = 133;
  static const int promptIcon = 134;
  static const int f103 = 103;
  // f104..f112：这一帧要画的文字。原生层不再带字体，只给排版结果
  // （正文、基线坐标、字号、配色、对齐），绘制全部由 Flutter 完成。
  // 列表元素本身是一个子列表，字段号与 enginekr 的 field::text_runs 段一致。
  static const int textRuns = 104;
  static const int runText = 105;
  static const int runSize = 106;
  static const int runColor = 107;
  static const int runOutline = 108;
  static const int runShadow = 109;
  static const int runAlign = 110;
  static const int runWidth = 111;
  static const int runBold = 112;
  // f113..f116：合成表面与画布尺寸的双向握手。请求里 f113/f114 是宿主本次
  // 传入缓冲区的宽高（游戏可能刚从 480x280 的启动选项窗口切到 1920x1080），
  // 回包 f115/f116 是引擎当前画布尺寸，宿主据此重新分配缓冲并映射点击坐标。
  static const int surfaceWidth = 113;
  static const int surfaceHeight = 114;
  static const int canvasWidth = 115;
  static const int canvasHeight = 116;
  // Optional KRKR presentation target, registered by the Android embedder.
  static const int krkrTextureToken = 180;
  static const int krkrTextureStatus = 181;
  // f117：影片音轨增益（0..1）。KAG 的 `@movie volume=` 落到引擎 VideoOverlay
  // 的 audioVolume，宿主据此给播放器设音量；缺省 1.0（原引擎默认满音量）。
  static const int movieAudioGain = 117;
  // f118..f122：**外字图像**（YU-RIS 的 CG 素材直接当字符画）。
  //
  // 外字不是系统字体渲染的字形：引擎把脚本里「CG 素材 → SIZE2 → MEIDO 着色
  // → MERGE2 进对话层」这条链归约成一条"图像字符"，像素来自图片本身
  // （见 Go 侧 rt/gfx_cgact.go 的 lowerGlyphChain）。因此 Flutter 必须自己
  // 加载这张图再贴到 (X, Y)。
  //
  // runImage = 空串 表示这一段是普通文字（画 runText）；非空则是外字，
  // runText 为空。runTint 有效位由 runHasTint 区分（0x000000 是合法着色）。
  static const int runImage = 118;
  static const int runImageWidth = 119;
  static const int runImageHeight = 120;
  static const int runTint = 121;
  static const int runHasTint = 122;
  // YU-RIS text style extension; additive so existing generic text field IDs remain stable.
  static const int runColor2 = 123;
  static const int runHasColor2 = 124;
  static const int runGradation = 125;
  static const int runStrokeColor = 126;
  static const int runStrokeWidth = 127;
  static const int runShadowX = 128;
  static const int runShadowY = 129;
  static const int runShadowColor = 130;
  static const int audioStartMs = 131;
  // f118: this playback event should start paused. KAG's SoundBuffer is paused before play().
  // 先播再暂停会让解码器发出可听见的起手音。
  static const int audioPaused = 118;
  // f135..f137：YU-RIS 单游戏启动配置（OpOpen 的可选请求字段）。
  //
  // 与 enginego/wire/op.go 的 FieldYurisPatch / FieldYurisFontFamily /
  // FieldYurisInitialFPS 对齐。契约是**加法**的：省略、空串或 u32=0 都表示
  // "自动/默认"，Go 侧对其它品牌完全不读这三项。宿主只在 brandId == 'yuris'
  // 时上送，其它品牌的 UI 与 wire 保持原样。
  static const int yurisPatch = 135;
  static const int yurisFontFamily = 136;
  static const int yurisInitialFps = 137;
  static const int rasterFrames = 189;
  static const int playbackFrames = 139;
  static const int retainedListSig = 140;
  static const int listRetained = 141;
  static const int playbackSnapshot = 142;
  static const int textPresentationPending = 143;
  static const int playbackMenuOwnsPointer = 166;
  static const int nativeCursorHidden = 164;
  static const int playbackModes = 165;
  static const int playbackPauseMs = 144;
  // Nested text-run field. Empty means the platform's normal fallback face.
  static const int runFontFamily = 145;
  static const int playbackMovie = 146;
  static const int playbackSurfaceMovies = 147;
  static const int saveAudioPositions = 148;
  static const int audioSerial = 149;
  // Audio-event subitems (inside f26 items; absent = legacy whole-file loop,
  // instant gain, rate 1.0). Mirrors enginego wire FieldAudio* constants.
  static const int audioLoopStartMs = 150;
  static const int audioLoopEndMs = 151;
  static const int audioFadeInMs = 152;
  static const int audioRate = 153;
  // Choice subitem (inside f33 items): true means the item is greyed out.
  static const int choiceDisabled = 35;
  // Text-run subitems (inside f104 items): Siglus text objects. Rotation is
  // degrees clockwise around (x, y); alpha only present when the run has one
  // (absent = opaque); vertical = top-to-bottom, columns right-to-left.
  static const int runRotation = 146;
  static const int runAlpha = 147;
  static const int runVertical = 148;
  // Text-run subitems (inside f104 items): composite sorter and WIPE band.
  // Order/layer place the run among draw-list ops; wipeOrder/wipeLayer are the
  // sorter WIPE partitions on; wipePartition is 0=none, 1=under, 2=target,
  // 3=over (zero when the engine does not stamp one).
  static const int runOrder = 149;
  static const int runLayer = 150;
  static const int runWipeOrder = 151;
  static const int runWipeLayer = 152;
  static const int runWipePartition = 153;
  // True for a run captured from the pre-wipe scene: the host paints it into
  // the old-scene pass so the transition crossfades both sides of the text.
  static const int runWipeOld = 154;
  // DFS insertion ordinal (1-based, 0 = none) and "before the op at that
  // ordinal" flag. Draw-list ops carry the same sequence, so text merges by
  // tree order instead of numeric sorter across sibling subtrees.
  static const int runSeq = 155;
  static const int runSeqBefore = 156;
  static const int runClipWidth = 167;
  static const int runRevealBands = 168;
  // Playback-movie subitems (inside f146/f147 items): Siglus global MOV rect
  // in engine coordinates. W/H absent or <= 0 keeps the legacy fullscreen
  // layout; keySkip is only written when true (absent reads as false);
  // picH/codedH only written for OMV when coded height exceeds picture height.
  static const int movieX = 150;
  static const int movieY = 151;
  static const int movieW = 152;
  static const int movieH = 153;
  static const int movieKeySkip = 154;
  static const int moviePicH = 155;
  static const int movieCodedH = 156;
}
