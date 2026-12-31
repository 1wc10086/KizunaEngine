import '../../../domain/model/engine_models.dart';

class PlayerState {
  final String speaker;
  final String text;
  final List<EngineChoice> choices;
  final List<SelectItem> selectItems;
  final Map<String, EngineFrame> selectFrames;
  final List<MapButton> mapButtons;
  final MapMask mapMask;
  final int width;
  final int height;
  final bool messageWindowVisible;
  /// 引擎已经把原版对话框画进帧里；宿主不再叠 Flutter 的 MessageBox。
  final bool engineMessageWindow;
  final bool awaitingName;
  /// awaitingName 是原版 GetYesNoMessage 时，宿主显示"是/否"而不是文本框。
  final bool promptIsYesNo;
  /// 引擎已经把 prompt 对话框画进帧；宿主不再叠 NameDialog。
  final bool enginePrompt;
  final EnginePromptDialog? hostDialog;
  final String namePrompt;
  final bool replayActive;
  /// 引擎 DIALOG[INPUTLIMIT] 字符上限（0 表示不限）。
  final int promptMaxLength;
  /// 引擎输入框里已有的文本。IME 覆盖层用它预填，玩家才能追加而不是覆盖。
  final String promptEdit;
  final bool backlogActive;
  final bool isAnimating;
  final bool nativeCursorHidden;
  /// 主界面菜单项；非空表示引擎停在标题菜单，此时不显示对话框、不响应"推进对白"。
  final List<TitleMenuItem> titleMenu;
  /// 正在播放的影片路径；非空时铺一层全屏播放器，脚本暂停。
  final String moviePath;
  /// 与 [moviePath] 配套的引擎序号：MovieLayer 回调 movieDone 时带上它，
  /// 上一次影片的迟到回调就不会把新影片（或已经结束的影片）当成播完。
  final int movieSerial;
  /// 影片音轨增益（0..1），来自引擎的 audioVolume（KAG 的 `@movie volume=`）。
  /// 默认 1.0：原引擎的播放器初值就是满音量，缺字段不能读成静音。
  final double movieAudioGain;
  final int movieStartMs;
  final bool moviePaused;
  final bool movieLoop;
  // Siglus global MOV rect in engine coordinates; w/h <= 0 = legacy
  // fullscreen. keySkip defaults true for the legacy movie op (no f154).
  final int movieX;
  final int movieY;
  final int movieW;
  final int movieH;
  final bool movieKeySkip;
  final int moviePicH;
  final int movieCodedH;
  /// Siglus draws its message text into the frame's text runs; when the
  /// current snapshot carries any, the Flutter MessageBox must hide or the
  /// line renders twice.
  final bool engineTextRuns;
  final List<EnginePlaybackMovie> surfaceMovies;
  /// 引擎请求宿主执行的界面动作（settings / exit）；serial 用来判重。
  final String hostRequest;
  final int hostRequestSerial;
  final bool auto;
  final bool skip;
  /// オート再生速度（引擎设置 0..100，越大越快）。宿主原来的固定
  /// 文本长度公式不读这个值，改设置不会生效，所以随状态一起同步。
  final int autoWait;
  final bool ready;
  final bool finished;
  final bool faulted;
  /// faulted/finished 时引擎侧最近一次 [EngineBridge.lastError] 快照（多行）。
  /// faulted 只是一个 step，引擎的 trace（例如 emecfg 缺失）只在 lastError 里；
  /// 不拉它，宿主就只能显示"出错了"，玩家无从判断是缺配置还是脚本坏了。
  final String faultReason;
  final String? error;
  final bool nativeEngineUnavailable;

  const PlayerState({
    this.speaker = '',
    this.text = '',
    this.choices = const <EngineChoice>[],
    this.selectItems = const <SelectItem>[],
    this.selectFrames = const <String, EngineFrame>{},
    this.mapButtons = const <MapButton>[],
    this.mapMask = const (has: false, width: 0, height: 0),
    this.width = 0,
    this.height = 0,
    this.messageWindowVisible = true,
    this.engineMessageWindow = false,
    this.awaitingName = false,
    this.promptIsYesNo = false,
    this.enginePrompt = false,
    this.hostDialog,
    this.promptMaxLength = 0,
    this.promptEdit = '',
    this.namePrompt = '',
    this.replayActive = false,
    this.backlogActive = false,
    this.isAnimating = false,
    this.nativeCursorHidden = false,
    this.titleMenu = const <TitleMenuItem>[],
    this.moviePath = '',
    this.movieSerial = 0,
    this.movieAudioGain = 1.0,
    this.movieStartMs = 0,
    this.moviePaused = false,
    this.movieLoop = false,
    this.movieX = 0,
    this.movieY = 0,
    this.movieW = 0,
    this.movieH = 0,
    this.movieKeySkip = true,
    this.moviePicH = 0,
    this.movieCodedH = 0,
    this.engineTextRuns = false,
    this.surfaceMovies = const [],
    this.hostRequest = '',
    this.hostRequestSerial = 0,
    this.auto = false,
    this.skip = false,
    this.autoWait = 50,
    this.ready = false,
    this.finished = false,
    this.faulted = false,
    this.faultReason = '',
    this.error,
    this.nativeEngineUnavailable = false,
  });

  PlayerState copyWith({
    String? speaker,
    String? text,
    List<EngineChoice>? choices,
    List<SelectItem>? selectItems,
    Map<String, EngineFrame>? selectFrames,
    List<MapButton>? mapButtons,
    MapMask? mapMask,
    int? width,
    int? height,
    bool? messageWindowVisible,
    bool? engineMessageWindow,
    bool? awaitingName,
    bool? promptIsYesNo,
    bool? enginePrompt,
    EnginePromptDialog? hostDialog,
    bool clearHostDialog = false,
    int? promptMaxLength,
    String? promptEdit,
    String? namePrompt,
    bool? replayActive,
    bool? backlogActive,
    bool? isAnimating,
    bool? nativeCursorHidden,
    List<TitleMenuItem>? titleMenu,
    String? moviePath,
    int? movieSerial,
    double? movieAudioGain,
    int? movieStartMs,
    bool? moviePaused,
    bool? movieLoop,
    int? movieX,
    int? movieY,
    int? movieW,
    int? movieH,
    bool? movieKeySkip,
    int? moviePicH,
    int? movieCodedH,
    bool? engineTextRuns,
    List<EnginePlaybackMovie>? surfaceMovies,
    String? hostRequest,
    int? hostRequestSerial,
    bool? auto,
    bool? skip,
    int? autoWait,
    bool? ready,
    bool? finished,
    bool? faulted,
    String? faultReason,
    String? error,
    bool clearError = false,
    bool? nativeEngineUnavailable,
  }) {
    return PlayerState(
      speaker: speaker ?? this.speaker,
      text: text ?? this.text,
      choices: choices ?? this.choices,
      selectItems: selectItems ?? this.selectItems,
      selectFrames: selectFrames ?? this.selectFrames,
      mapButtons: mapButtons ?? this.mapButtons,
      mapMask: mapMask ?? this.mapMask,
      width: width ?? this.width,
      height: height ?? this.height,
      messageWindowVisible:
          messageWindowVisible ?? this.messageWindowVisible,
      engineMessageWindow:
          engineMessageWindow ?? this.engineMessageWindow,
      awaitingName: awaitingName ?? this.awaitingName,
      promptIsYesNo: promptIsYesNo ?? this.promptIsYesNo,
      enginePrompt: enginePrompt ?? this.enginePrompt,
      hostDialog: clearHostDialog ? null : hostDialog ?? this.hostDialog,
      promptMaxLength: promptMaxLength ?? this.promptMaxLength,
      promptEdit: promptEdit ?? this.promptEdit,
      namePrompt: namePrompt ?? this.namePrompt,
      replayActive: replayActive ?? this.replayActive,
      backlogActive: backlogActive ?? this.backlogActive,
      isAnimating: isAnimating ?? this.isAnimating,
      nativeCursorHidden: nativeCursorHidden ?? this.nativeCursorHidden,
      titleMenu: titleMenu ?? this.titleMenu,
      moviePath: moviePath ?? this.moviePath,
      movieSerial: movieSerial ?? this.movieSerial,
      movieAudioGain: movieAudioGain ?? this.movieAudioGain,
      movieStartMs: movieStartMs ?? this.movieStartMs,
      moviePaused: moviePaused ?? this.moviePaused,
      movieLoop: movieLoop ?? this.movieLoop,
      movieX: movieX ?? this.movieX,
      movieY: movieY ?? this.movieY,
      movieW: movieW ?? this.movieW,
      movieH: movieH ?? this.movieH,
      movieKeySkip: movieKeySkip ?? this.movieKeySkip,
      moviePicH: moviePicH ?? this.moviePicH,
      movieCodedH: movieCodedH ?? this.movieCodedH,
      engineTextRuns: engineTextRuns ?? this.engineTextRuns,
      surfaceMovies: surfaceMovies ?? this.surfaceMovies,
      hostRequest: hostRequest ?? this.hostRequest,
      hostRequestSerial: hostRequestSerial ?? this.hostRequestSerial,
      auto: auto ?? this.auto,
      skip: skip ?? this.skip,
      autoWait: autoWait ?? this.autoWait,
      ready: ready ?? this.ready,
      finished: finished ?? this.finished,
      faulted: faulted ?? this.faulted,
      faultReason: faultReason ?? this.faultReason,
      error: clearError ? null : (error ?? this.error),
      nativeEngineUnavailable: clearError
          ? false
          : nativeEngineUnavailable ??
              (error == null ? this.nativeEngineUnavailable : false),
    );
  }
}

