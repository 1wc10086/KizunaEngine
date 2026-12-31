import 'dart:typed_data';

import '../../core/bridge/engine_error.dart';
import '../../core/bridge/protocol_consts.dart';
import 'draw_list.dart';

enum EngineStep {
  cont,
  awaitInput,
  awaitChoice,
  awaitSelect,
  wait,
  finished,
  faulted,
  awaitName,
  /// 停在主界面（标题菜单），等宿主回传点击。
  awaitTitle,
  /// 脚本在等影片播完，宿主播完调 movieDone。
  awaitMovie;

  static EngineStep fromValue(int value) {
    switch (value) {
      case KzStep.awaitInput:
        return EngineStep.awaitInput;
      case KzStep.awaitChoice:
        return EngineStep.awaitChoice;
      case KzStep.awaitSelect:
        return EngineStep.awaitSelect;
      case KzStep.wait:
        return EngineStep.wait;
      case KzStep.finished:
        return EngineStep.finished;
      case KzStep.faulted:
        return EngineStep.faulted;
      case KzStep.awaitTitle:
        return EngineStep.awaitTitle;
      case KzStep.awaitMovie:
        return EngineStep.awaitMovie;
      case KzStep.awaitName:
        return EngineStep.awaitName;
      case KzStep.cont:
        return EngineStep.cont;
      default:
        // 引擎只定义 0–9。未知值意味着原生库和 Dart 协议版本不匹配：把它当成
        // "继续"会让宿主在没有合法画面/输入语义的情况下推进脚本，故障反而被
        // 掩盖。报错让玩家看到版本不一致，而不是在错误的状态里丢剧情。
        throw KzEngineException('unknown engine step $value');
    }
  }
}

typedef OpenResult = ({
  bool ok,
  int width,
  int height,
  String title,
  String version,
  String brandId,
});
typedef EngineInfo = ({
  int width,
  int height,
  String title,
  int sceneCount,
  int entryCount
});
typedef EngineText = ({String speaker, String text, int awaiting});
typedef EngineChoice = ({String name, int value, bool disabled});
typedef EngineScene = ({
  int id,
  String name,
  int group,
  int index,
  String title,
  List<String> images,
  bool unlocked
});
typedef EngineSlot = ({
  int index,
  String title,
  String savedAt,
  String summary,
  bool exists
});
typedef AudioEvent = ({
  int kind,
  String path,
  double volume,
  bool loop,
  int channel,
  int group,
  List<String> names,
  int frames,
  // 播放事件要以暂停状态起步（KAG 的 `paused` 在 `play()` 之前设置）。
  bool paused,
  int startMs,
  int serial,
  // Siglus additive fields (absent = legacy): loop region in ms (0 = whole
  // file), fade-in duration in ms (0 = instant), playback rate (absent = 1).
  int loopStartMs,
  int loopEndMs,
  int fadeInMs,
  double rate,
});
typedef EngineState = ({
  String bgm,
  int pc,
  int scene,
  bool animating,
  int waitMs,
  bool messageWindowVisible,
  // 这一帧的对话框是否已经由引擎画进帧位图；为 true 时 Flutter 不应再叠 MessageBox。
  bool engineMessageWindow,
  bool awaitingName,
  // AwaitingName 对应的如果是原版 GetYesNoMessage，宿主应显示“是/否”。
  bool promptIsYesNo,
  // 引擎已经把 prompt 对话框画进帧；宿主不再叠 NameDialog，文字输入只留 IME。
  bool enginePrompt,
  int promptMaxLength,
  bool backlogActive,
  bool replayActive,
  int instructionStart,
  String namePrompt,
  // 引擎请求宿主执行的动作（settings/exit）；serial 单调递增用于判重。
  String hostRequest,
  int hostRequestSerial,
  // 自动推进/跳过策略：当前句是否未读 + 原版两个开关 + オート速度(0..100)。
  bool messageUnread,
  bool ceaseSkip,
  bool skipUnread,
  int autoWait,
  bool autoActive,
  bool skipActive,
});
typedef TextEntry = ({String id, String text, String file});
typedef BrandInfo = ({String id, String name});
typedef MapButton = ({
  int index,
  String image,
  int x,
  int y,
  int width,
  int height,
  int value,
  String label
});
typedef MapMask = ({bool has, int width, int height});
typedef SelectItem = ({
  int index,
  String text,
  String frame,
  int x,
  int y,
  int width,
  int height,
  int textX,
  int textY,
  int alignment,
  int defaultColor,
  int selectColor,
  // Same additive disabled bit as choices (subitem 35); older engines never
  // send it, so it reads as enabled.
  bool disabled
});
typedef EngineFrame = ({int width, int height, Uint8List pixels});
// 引擎排版好的一段文字。原生层不再带字体，Flutter 只按这些参数把字画上去：
// x/y 是基线起点，width 是这一行的可用宽度（对齐用它算），color/outline 是 0xAARRGGBB。
typedef TextRevealBand = ({int left, int right, int opacity});

typedef TextRun = ({
  String text,
  int x,
  int y,
  int size,
  int color,
  int outline,
  int shadow,
  int color2,
  bool hasColor2,
  int gradation,
  int strokeColor,
  int strokeWidth,
  int shadowX,
  int shadowY,
  int shadowColor,
  int align,
  int width,
  bool bold,
  String fontFamily,
  // 外字图像（YU-RIS 把 CG 素材直接当字符画）。非空时这一段不是字体字形，
  // 宿主必须按 image 资产加载图片、按 imageWidth/imageHeight 缩放、按
  // imageTint 乘法着色后贴到 (x, y)；此时 text 为空串。
  String image,
  int imageWidth,
  int imageHeight,
  int imageTint,
  bool imageHasTint,
  // Siglus text-object fields: clockwise rotation in degrees around the run
  // origin (0 = none), opacity 0..1 (absent on the wire = 1.0), and vertical
  // layout (glyphs top-to-bottom, columns right-to-left).
  double rotation,
  double alpha,
  bool vertical,
  // Composite sorter of the source node (merged with draw-list op sorters)
  // and the WIPE band this run belongs to: wipePartition is 0=none,
  // 1=under, 2=target, 3=over.
  int order,
  int layer,
  int wipeOrder,
  int wipeLayer,
  int wipePartition,
  bool wipeOld,
  // DFS insertion ordinal in the flattened sprite stream (0 = none) and
  // whether the run goes before the op at that ordinal.
  int seq,
  bool seqBefore,
  int clipWidth,
  List<TextRevealBand> revealBands,
});
// 一帧的文字快照。引擎在合成阶段就排好版（折行、基线、颜色），宿主只负责按
// [TextRun] 画出来；旧库不返回 f104 时是空列表，宿主退化成"只画位图"。
typedef TextRunSnapshot = List<TextRun>;
// OpFrame(37) 返回的"一帧快照"：text/state/audio 用的字段号与旧 op 完全一致，
// 因此和 text()/state()/audio() 共用同一套解析函数（_parseText/_parseState/_parseAudio）。
// runs 是这一帧要叠上去的文字（f104）；旧库不返回该字段时为空列表。
typedef EngineFrameSnapshot = ({
  EngineStep step,
  EngineText text,
  EngineState state,
  List<AudioEvent> audio,
  TextRunSnapshot runs,
  EnginePlaybackMovie? movie,
  List<EnginePlaybackMovie>? surfaceMovies,
});
typedef EnginePlaybackFrame = ({
  EngineStep step,
  bool inputAccepted,
  bool textPresentationPending,
  bool nativeCursorHidden,
  bool menuOwnsPointer,
  EngineFrameSnapshot? snapshot,
  KzFramePacket? packet,
  TextRunSnapshot runs,
  EnginePlaybackMovie? movie,
  List<EnginePlaybackMovie>? surfaceMovies,
});

typedef EnginePlaybackMovie = ({
  String path,
  int serial,
  int startMs,
  double gain,
  bool paused,
  bool loop,
  // Siglus global MOV rect in engine coordinates (w/h <= 0 = legacy
  // fullscreen-centred layout), whether the player may skip with a tap, and
  // the OMV picture/coded heights for cropping the bottom alpha strip.
  int x,
  int y,
  int w,
  int h,
  bool keySkip,
  int picH,
  int codedH,
});
typedef EngineAudioPosition = ({int channel, int serial, int positionMs});

typedef EngineMovieProgress = ({int serial, int positionMs, int loops});

// OpCompose 的结果：dirty 为假表示这一帧字节没变（Go 侧一个字节都不写），
// runs 仍是最近一次合成收进来的那一批；为真时 dst 已被写满，runs 属于这一帧。
// width/height 是引擎当前画布尺寸（0 表示旧库没返回）。游戏切换分辨率时
// （krkr 的启动选项窗口 480x280 -> 正片 1920x1080）宿主据此重新分配缓冲。
typedef ComposeResult = ({bool dirty, TextRunSnapshot runs, int width, int height});
typedef SlotPreview = ({
  String savedAt,
  String summary,
  String speaker,
  String text,
  int width,
  int height,
  Uint8List pixels
});
typedef CgGroup = ({String name, List<CgVariant> variants});
// 一个 CG 变体：images 是合成用的图层名，unlocked 来自全局存档的解锁位。
typedef CgVariant = ({List<String> images, bool unlocked});
// 主界面菜单项。坐标/尺寸是游戏坐标系（1024x768 那一套），
// 宿主按 FramePainter 的缩放比换算成逻辑像素。
typedef TitleMenuItem = ({
  String key,
  String label,
  int x,
  int y,
  int width,
  int height,
  bool enabled
});
// 待播影片：path 是绝对路径（宿主交给 fvp），serial 用来判重。
typedef MovieRequest = ({String path, int serial, double audioGain});
// 引擎自绘的输入框快照（Op 43）。active 为 false 表示当前没有输入框。
// edit 是引擎里已存在的值：宿主必须把它预填进输入层，否则玩家第一次按键会
// 覆盖原名而不是在原名后追加。maxLength 为 0 表示不限制。
typedef EnginePromptDialog = ({
  bool active,
  int serial,
  bool yesNo,
  String title,
  String prompt,
  String edit,
  int maxLength,
  int defaultButton,
  List<EnginePromptButton> buttons,
});
typedef EnginePromptButton = ({
  String id,
  String label,
  int code,
  int x,
  int y,
  int width,
  int height,
});
typedef DetectResult = ({String brandId, String brandName});

