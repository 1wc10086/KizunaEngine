import 'dart:typed_data';

import 'package:flutter/foundation.dart';

import '../../domain/model/engine_models.dart' show TextRevealBand;
import 'draw_list.dart';

/// 引擎交给宿主绘制的一段文字（frame 通道内的不可变 DTO）。
///
/// 字形不再栅格进帧位图：折行、基线、行距仍由引擎算好，Flutter 只按
/// [x]/[y]（引擎坐标系，与帧位图同尺寸）用平台字体画出来。这样不需要内置 TTF，
/// 又保留了原版排版坐标。[y] 是基线而不是顶边：Flutter 字体的 ascent 与旧内嵌
/// 字体不同，按顶边对齐会让整行上下漂移。
///
/// 引擎的 align 字段不往下带：引擎已经把 [x] 算成这一行的实际起点，宿主按左
/// 对齐画即可。
class TextRun {
  final String text;
  final int x;
  final int y;

  /// 字号（引擎像素）。
  final int size;

  /// 正文色，0xAARRGGBB。
  final int color;

  /// 描边色，0xAARRGGBB；alpha 为 0 表示不描边。
  final int outline;

  /// legacy scalar shadow offset for older engines.
  final int shadow;

  /// Plain and gradient end colors, 0xAARRGGBB / 0xRRGGBB.
  final int color2;
  final bool hasColor2;
  final int gradation;

  /// Explicit style components added to the YU-RIS frame protocol.
  final int strokeColor;
  final int strokeWidth;
  final int shadowX;
  final int shadowY;
  final int shadowColor;

  /// Width of the row available to text (engine pixels, zero means unlimited).
  final int width;

  /// Visible width of a revealing glyph without changing its layout.
  final int clipWidth;
  final List<TextRevealBand> revealBands;

  final bool topAligned;
  final bool pixelsPresent;
  final bool disableAntialias;
  final bool bold;
  final String fontFamily;

  /// Image glyph asset name (YU-RIS uses CG assets directly as characters).
  ///
  /// When non-empty, the run is an image rather than text; render it at the supplied
  /// image dimensions and apply [imageTint] at ([x], [y]).
  final String image;
  final int imageWidth;
  final int imageHeight;

  /// 0xRRGGBB 乘法着色；有效位由 [imageHasTint] 区分（0 是合法着色值）。
  final int imageTint;
  final bool imageHasTint;

  /// Siglus text-object fields: clockwise rotation in degrees around the run
  /// origin (x, y); opacity multiplier 0..1; vertical layout.
  final double rotation;
  final double alpha;
  final bool vertical;

  /// Composite sorter of the run's source node in the engine render tree.
  /// Draw-list ops carry the same space, so the painter merges both streams
  /// in the original stable order instead of always putting text on top.
  final int order;
  final int layer;

  /// Sorter WIPE partitions on (the whole MWND/BTNSEL/OBJECT subtree shares
  /// one) and the run's band: 0 = no wipe, 1 = under, 2 = target, 3 = over.
  final int wipeOrder;
  final int wipeLayer;
  final int wipePartition;

  /// True when the run comes from the pre-wipe scene snapshot: it belongs to
  /// the old-scene pass so the transition crossfades old text against new.
  final bool wipeOld;

  /// DFS insertion ordinal (1-based, 0 = none) shared with draw-list ops.
  /// When set, the painter orders by [seq] first and only uses
  /// (order, layer) to break ties inside one object group. [seqBefore] means
  /// the group drew no sprite, so the run goes before the op at [seq].
  final int seq;
  final bool seqBefore;

  const TextRun({
    required this.text,
    required this.x,
    required this.y,
    required this.size,
    required this.color,
    this.outline = 0,
    this.shadow = 0,
    this.color2 = 0,
    this.hasColor2 = false,
    this.gradation = 0,
    this.strokeColor = 0,
    this.strokeWidth = 0,
    this.shadowX = 0,
    this.shadowY = 0,
    this.shadowColor = 0,
    this.width = 0,
    this.clipWidth = 0,
    this.revealBands = const [],
    this.topAligned = false,
    this.pixelsPresent = false,
    this.disableAntialias = false,
    this.bold = false,
    this.fontFamily = '',
    this.image = '',
    this.imageWidth = 0,
    this.imageHeight = 0,
    this.imageTint = 0,
    this.imageHasTint = false,
    this.rotation = 0,
    this.alpha = 1.0,
    this.vertical = false,
    this.order = 0,
    this.layer = 0,
    this.wipeOrder = 0,
    this.wipeLayer = 0,
    this.wipePartition = 0,
    this.wipeOld = false,
    this.seq = 0,
    this.seqBefore = false,
  });

  /// 这一段是否是外字图像（而不是字体字形）。
  bool get isImage => image.isNotEmpty;

  /// 这一帧是否带 WIPE 分区信息（1..3；0 是旧引擎的缺省）。
  bool get hasWipePartition => wipePartition >= 1 && wipePartition <= 3;
}

/// 一帧合成结果。[generation] 是发布序号（单调递增），用来判定"这是不是新的一帧"。
///
/// [bitmap] 只在位图内容真的换了时自增。合成侧会复用像素缓冲（三块轮转，见
/// PlayerNotifier._nextPixelBuffer），所以 `identical(bytes)` 不再能代表"同一张图"；
/// 顶层框架要判断"要不要重新解码成 ui.Image"，看的就是这个号。只换文字的那次
/// 发布沿用上一个 bitmap 号，宿主因此不会白解一遍同样的像素。
///
/// [bytes] 交给 UI 后只读：合成侧在它被轮转回写之前不会碰它（中间隔着解码完成），
/// [runs] 与这一帧配套的文字覆盖层，同样只读。
class FrameData {
  final Uint8List bytes;
  final int? textureId;
  final int width;
  final int height;
  final int generation;
  final int bitmap;
  final bool bgra;
  final List<TextRun> runs;

  /// GPU 合成清单（非空表示这一帧走清单路径，[bytes] 为空）。
  ///
  /// 两种模式互斥：
  ///   - 清单模式：宿主按 [drawList] 逐层 drawImageRect，纹理来自缓存；
  ///   - 位图模式：[bytes] 是引擎已经 CPU 合成好的整屏 BGRA。
  final KzDrawList? drawList;

  const FrameData({
    required this.bytes,
    required this.width,
    required this.height,
    required this.generation,
    required this.bitmap,
    this.textureId,
    this.bgra = false,
    this.runs = const <TextRun>[],
    this.drawList,
  });

  /// 这一帧是否走 GPU 清单路径。
  bool get isDrawList => drawList != null;
}

/// 合成 isolate → UI 的帧通道（播放页专用）。
///
/// 帧位图以前挂在 Riverpod 的 PlayerState 上，每合成一帧就整份 state 换一次，
/// 播放页所有 playerProvider 订阅者（画面、文本框、按钮、overlay）都要跟着重算一遍
/// 选择器；而位图实际只影响画面本身。拆到这里之后，帧到达只惊动监听 [frame] 的
/// FrameSourceView，其余控件不再跟着 30fps 抖。
class FrameBus {
  /// 最新一帧；null 表示还没合成过。
  final ValueNotifier<FrameData?> frame = ValueNotifier<FrameData?>(null);

  /// 已真正画到屏幕上（不是只 publish）的最大 [FrameData.generation]。
  ///
  /// [FrameView] 在接收并提交该代次的位图/清单后的下一帧回调里上报；清单模式
  /// 不再经过异步解码，位图模式必须等对应 bitmap 的解码被接受（回退路径也
  /// 算）。播放通道把离散输入的放行挂在"目标代次已绘制"上：只看 publish 会让
  /// 第二个点击插在第一个点击的画面之前。
  final ValueNotifier<int> painted = ValueNotifier<int>(0);

  int get paintedGeneration => painted.value;

  /// UI 上报某一代次已绘制。只接受单向前进，重复/迟到的旧代次忽略。
  void markPainted(int generation) {
    // dispose 之后迟到的帧回调不能再写已销毁的 ValueNotifier（会断言崩）。
    if (_disposed || generation <= painted.value) {
      return;
    }
    painted.value = generation;
  }

  // UI 解码超过这个时长还没结束就当作卡住：不再拦合成，画面优先。
  static const int _decodeStuckMs = 300;

  int _generation = 0;
  int _bitmap = 0;
  bool _decoding = false;
  int _decodeSince = 0;
  bool _disposed = false;

  /// 发布一帧。[bytes] 从此只读，由调用方保证不再写。
  ///
  /// [runs] 是这一帧的文字覆盖层：位图与文字必须同批发布，文字坐标只对刚合成
  /// 的这一帧有效，分成两次通知会让画面和文字错开一拍。
  ///
  /// [bitmapChanged] 为 false 表示位图像素与上一帧完全相同（只是文字变了）：
  /// 复用上次的 bitmap 号，FrameView 就不会白解一遍 ui.Image。
  /// Frames are scheduled by the platform texture producer. Notify the UI
  /// only when the texture or its geometry changes.
  void publishTexture(int id, int width, int height) {
    if (_disposed) return;
    final previous = frame.value;
    if (previous?.textureId == id &&
        previous?.width == width && previous?.height == height) {
      return;
    }
    frame.value = FrameData(
      bytes: Uint8List(0),
      width: width,
      height: height,
      generation: ++_generation,
      bitmap: _bitmap,
      textureId: id,
    );
  }

  void publish(Uint8List bytes,
      {required int width,
      required int height,
      List<TextRun> runs = const <TextRun>[],
      bool bgra = false,
      bool bitmapChanged = true}) {
    if (_disposed) {
      return;
    }
    _generation++;
    if (bitmapChanged) {
      _bitmap++;
    }
    frame.value = FrameData(
      bytes: bytes,
      width: width,
      height: height,
      generation: _generation,
      bitmap: _bitmap,
      bgra: bgra,
      runs: runs,
    );
  }

  /// 发布一帧 GPU 合成清单（不经过位图解码）。
  ///
  /// 与 [publish] 的区别：清单模式的"像素"活在宿主纹理缓存里，FrameBus
  /// 只需通知"这份清单是新的"。generation 仍自增（FrameView 据此判断换帧），
  /// bitmap 不自增（没有位图可解码，避免下游误判要重建 ui.Image）。
  void publishDrawList(KzDrawList list, List<TextRun> runs) {
    if (_disposed) {
      return;
    }
    _generation++;
    frame.value = FrameData(
      bytes: Uint8List(0),
      width: list.width,
      height: list.height,
      generation: _generation,
      bitmap: _bitmap,
      runs: runs,
      drawList: list,
    );
  }

  /// UI isolate 解码忙闲上报（FrameView 驱动）。
  void setDecoding(bool value) {
    if (_disposed || value == _decoding) {
      return;
    }
    _decoding = value;
    _decodeSince = value ? DateTime.now().millisecondsSinceEpoch : 0;
  }

  /// 合成侧背压：UI 正在解码（且没卡死）时为真，这一次合成触发就跳过。
  ///
  /// 跳过不丢画面：Go 侧每次合成都是按引擎当前状态重算整帧、dirty 判定只决定要不要回包，
  /// 下一次触发拿到的仍是最新状态，只是这一拍的采样点往后挪一个 tick；
  /// 反过来，UI 解不完的帧本来也会在 FrameView 里被更新的帧顶掉，先去要它只是白跑一趟
  /// 合成 + 3.7MB 拷回。
  bool get decodeBusy {
    if (!_decoding) {
      return false;
    }
    final now = DateTime.now().millisecondsSinceEpoch;
    return now - _decodeSince < _decodeStuckMs;
  }

  void dispose() {
    _disposed = true;
    frame.dispose();
    painted.dispose();
  }
}
