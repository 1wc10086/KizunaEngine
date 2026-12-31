import 'dart:async';
import 'dart:convert';
import 'dart:typed_data';
import 'dart:ui' as ui;

import 'package:flutter/material.dart';
import 'package:flutter/physics.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:kizuna_engine/l10n/app_localizations.dart';
import 'package:path/path.dart' as p;

import '../../core/audio/game_audio.dart' as audio_core;
import '../../core/bridge/engine_bridge.dart';
import '../../core/platform/app_paths.dart';
import '../../core/platform/external_links.dart';
import '../../core/platform/platform_info.dart';
import '../../core/platform/wakelock.dart';
import '../../core/settings/settings_snapshot.dart';
import '../../core/widgets/kizuna_loading.dart';
import '../settings/viewmodel/settings_notifier.dart';
import '../statistics/viewmodel/usage_notifier.dart';
import 'controls.dart';
import 'frame_painter.dart' show decodeRgbaImage;
import 'player_chrome.dart';
import 'player_notifier.dart';
import 'player_orientation.dart';
import 'player_session_service.dart';

class PlayerScreen extends ConsumerStatefulWidget {
  final String dir;
  final ScanEntry? entry;

  const PlayerScreen({super.key, required this.dir, this.entry});

  @override
  ConsumerState<PlayerScreen> createState() => _PlayerScreenState();
}

class _PlayerScreenState extends ConsumerState<PlayerScreen>
    with TickerProviderStateMixin {
  static const Duration _hideDelay = Duration(seconds: 4);

  /// 播放页默认横屏（需求：进游戏就是全屏横屏画面）。
  ///
  /// 初值给 true 是为了"第一帧就对"：initState 里发出横屏请求，但平台把
  /// 屏幕转过来要一两帧，这期间 MediaQuery 仍是竖屏。若按 MediaQuery 决定
  /// 布局，用户会先看到一帧竖屏工具条再被掰成横屏。
  bool _landscape = true;
  bool _toolbarVisible = true;

  /// 还在等平台真正切到横屏。为 true 时忽略"竖屏"的 MediaQuery 结果，
  /// 避免上面说的闪一帧；一旦看到横屏就清除。
  ///
  /// 不能无限等：Android 16 起大屏会忽略应用的方向锁，折叠屏/平板也可能
  /// 一直保持竖屏。[_landscapeWait] 到期就接受真实朝向，避免永远按横屏
  /// 布局渲染一个竖屏窗口。
  bool _awaitingLandscape = true;
  Timer? _landscapeWait;
  Orientation? _orientation;
  Timer? _hideTimer;

  /// 工具条显隐的弹簧动画值（1 = 就位、0 = 完全沉到屏幕下方）。
  ///
  /// 显隐目标仍由 [_toolbarVisible] 表达（定时自动收起等逻辑读它），
  /// 本控制器只负责从当前值弹簧到目标值；中途再点按时从当前形变位置
  /// 继续，不会跳回起点。
  late final AnimationController _toolbarAnim = AnimationController(
    vsync: this,
    duration: const Duration(milliseconds: 350),
    value: 1,
  );

  /// 轻欠阻尼（0.75）：弹出时工具条会冲过头再回弹，像被弹簧顶出来；
  /// 临界阻尼的"恰好停稳"在这里反而显得迟钝。
  static final SpringDescription _toolbarSpring =
      SpringDescription.withDampingRatio(
    mass: 1,
    stiffness: 220,
    ratio: 0.75,
  );

  /// 本页挂到全局音频实例上的引用；dispose 时用它摘回调、停声音。
  audio_core.GameAudio? _audio;

  void _setToolbarVisible(bool visible, {bool animate = true}) {
    _toolbarVisible = visible;
    if (!animate) {
      _toolbarAnim.value = visible ? 1 : 0;
      return;
    }
    _toolbarAnim.animateWith(
      SpringSimulation(
        _toolbarSpring,
        _toolbarAnim.value,
        visible ? 1.0 : 0.0,
        0,
      ),
    );
  }

  @override
  void initState() {
    super.initState();
    // 游玩期间屏幕常亮：这里开、dispose 里关。平台无实现时服务内部静默降级。
    unawaited(setPlayerKeepScreenOn(true));
    // 姿态请求放在首帧前：整个播放页从出现起就是横屏沉浸式。
    if (isMobilePlatform) {
      unawaited(enterPlayerLandscape());
      // 600ms 后无论平台有没有真的转过来都接受真实方向：横屏请求在某些
      // 设备上会被系统忽略，一直按横屏排版只会得到一块竖着的黑边画面。
      _landscapeWait = Timer(const Duration(milliseconds: 600), () {
        if (!mounted || !_awaitingLandscape) {
          return;
        }
        setState(() {
          _awaitingLandscape = false;
          _landscape = MediaQuery.orientationOf(context) == Orientation.landscape;
        });
        _setToolbarVisible(true);
        _scheduleHide();
      });
    } else {
      _awaitingLandscape = false;
    }
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      final audio = ref.read(globalAudioProvider);
      audio.pcmReader = (path, bytes) async {
        if (!mounted) {
          return Uint8List(0);
        }
        final session = ref.read(playerSessionServiceProvider);
        if (session == null) {
          return Uint8List(0);
        }
        return session.readPcm(path, bytes);
      };
      audio.onCompleted = (file, voice, channel) {
        // 页面不再直接接触 EngineBridge：回执经 service seam 转发，
        // 会话尚未建立时 service 为 null，回执自然丢弃（与原行为一致）。
        ref.read(playerSessionServiceProvider)?.audioDone(
              file: file,
              voice: voice,
              channel: channel,
            );
      };
      audio.onTaggedCompleted = (file, voice, channel, serial) {
        ref.read(playerSessionServiceProvider)?.audioDone(
              file: file,
              voice: voice,
              channel: channel,
              serial: serial,
            );
      };
      ref.read(playerProvider.notifier).attachAudio(_RealAudioAdapter(audio));
      _audio = audio;
      _recordGameOpen();
      final current = ref.read(playerProvider);
      if (!current.ready && current.error == null) {
        _start();
      }
    });
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final orientation = MediaQuery.of(context).orientation;
    if (orientation == _orientation) {
      return;
    }
    _orientation = orientation;
    if (_awaitingLandscape) {
      if (orientation != Orientation.landscape) {
        return;
      }
      _awaitingLandscape = false;
      _landscapeWait?.cancel();
      _landscapeWait = null;
    }
    _landscape = orientation == Orientation.landscape;
    _setToolbarVisible(true);
    _scheduleHide();
  }

  /// 记一次游戏打开（使用统计 + 最近游玩条）。放在页面入口而不是卡片点击处：
  /// 深链接、桌面快捷方式、最近列表进来的路径最终都汇到这个页面，记在这里
  /// 一处就不会漏、也不会重复。
  void _recordGameOpen() {
    final entry = widget.entry;
    unawaited(
      ref
          .read(usageStatsProvider.notifier)
          .recordGameOpen(
            directory: widget.dir,
            // 深链接没有库条目时用目录名兜底展示；库扫描完成后列表
            // 会以条目为准（见 recentGameEntriesProvider 的对齐）。
            name: entry?.name ?? p.basename(widget.dir),
            coverPath: entry?.coverPath ?? '',
            brandId: entry?.brandId ?? '',
            brandName: entry?.brandName ?? '',
            extraDirs: entry?.extraDirs ?? const <String>[],
          )
          .then<void>((_) {}, onError: (Object _, StackTrace __) {}),
    );
  }

  @override
  void dispose() {
    _hideTimer?.cancel();
    _hideTimer = null;
    _landscapeWait?.cancel();
    _landscapeWait = null;
    _toolbarAnim.dispose();
    unawaited(setPlayerKeepScreenOn(false));
    final audio = _audio;
    if (audio != null) {
      // 摘掉挂在全局音频实例上的回调并停掉所有声音。退出路径不止 _exit
      // 一条（系统返回可直接 pop），只靠 notifier 销毁时的停止存在被存活
      // 引用拖住的风险；Widget dispose 是每条路径必达的，用它兜底。
      audio.pcmReader = null;
      audio.onCompleted = null;
      audio.onTaggedCompleted = null;
      unawaited(audio.stopAll());
    }
    unawaited(leavePlayer());
    unawaited(restoreSystemUi());
    super.dispose();
  }

  Future<void> _start() async {
    if (!mounted) {
      return;
    }
    final entry = widget.entry;
    final brandId = entry?.brandId ?? '';
    // 缓存目录准备（appCacheRoot 的 mkdir）与引擎 isolate 启动互不依赖：
    // 这里先发起但不等，notifier 在 spawn 之后再收口，两边重叠执行；
    // 失败（无平台实现/无权限）回退空串，引擎走自己的临时目录策略。
    final cacheDir = _prepareCacheDir();
    if (!mounted) {
      return;
    }
    await ref.read(playerProvider.notifier).start(
          widget.dir,
          brandId: brandId,
          extraDirs: entry?.extraDirs ?? const <String>[],
          cacheDir: cacheDir,
        );
  }

  /// 准备缓存根目录：`<appSupport>/cache/kizuna`。
  ///
  /// 这里只给"根"，每个游戏自己的子目录由引擎按游戏目录的 md5 建
  /// （见 Go 侧 core.GameCacheDir），最终路径是 `cache/kizuna/<md5>/`：
  /// 同一部游戏每次游玩都落到同一个目录，不同游戏的音频物化文件、
  /// engine.log 互不覆盖，卸载游戏时也能整目录删掉。
  ///
  /// 用应用私有缓存而不是临时目录：临时目录会被系统在存储紧张时清掉，
  /// 玩家下次进游戏就得重新物化几百 MB 音频；私有目录跟着应用走，卸载时才删。
  Future<String> _prepareCacheDir() async {
    try {
      return (await appCacheRoot()).path;
    } catch (_) {
      return '';
    }
  }

  void _scheduleHide() {
    _hideTimer?.cancel();
    _hideTimer = null;
    // 只有横屏自动收起：横屏是沉浸式全屏，工具条会盖住引擎画在底部的内容；
    // 竖屏保留常驻工具条（画面本来就窄，收起后玩家找不到入口）。
    if (!_landscape || !_toolbarVisible) {
      return;
    }
    // 引擎自绘品牌（dxlib）不自动收起：宿主黑边热区可能窄到无法点中，
    // 工具条是唯一稳定的退出/菜单入口。
    if (ref.read(playerProvider.notifier).engineDrawnUi) {
      return;
    }
    _hideTimer = Timer(_hideDelay, () {
      if (!mounted) {
        return;
      }
      _setToolbarVisible(false);
    });
  }

  void _toggleToolbar() {
    _setToolbarVisible(!_toolbarVisible);
    _scheduleHide();
  }

  /// 工具条是否正覆盖在引擎画面上。
  ///
  /// 引擎自绘的工具按钮（PURE_GODDESS/SORETUMA 的 SYS_QB*）位于画面内
  /// y≈204..240，而横屏黑边呼出热区是整条左右边缘：黑边很窄时（部分机型
  /// hotWidth 只有几十像素）两者可能重叠，点引擎按钮会先命中热区，只切换
  /// 工具条而不触发按钮——这就是"点工具按钮没反应"的宿主侧原因。因此
  /// 引擎自绘界面的作品不放置任何宿主热区，点击必须完整落到引擎。
  ///
  /// 注意：这里只影响热区与宿主覆盖层，**不能**用来拦舞台层的点击转发
  /// （那是 overlayActive 的事），否则引擎自绘的主界面/菜单会全部点不动。
  bool get _engineOwnsScreen {
    final notifier = ref.read(playerProvider.notifier);
    if (notifier.engineDrawnUi) {
      return true;
    }
    final state = ref.read(playerProvider);
    return state.engineMessageWindow ||
        state.titleMenu.isNotEmpty ||
        state.moviePath.isNotEmpty;
  }

  void _toggleOrientation() {
    final next = !_landscape;
    setState(() {
      _landscape = next;
      // 用户手动切了方向：之后以真实朝向为准，不再等"自动横屏"。
      _awaitingLandscape = false;
    });
    _setToolbarVisible(true);
    if (next) {
      unawaited(enterPlayerLandscape());
    } else {
      unawaited(enterPortrait());
    }
    _scheduleHide();
  }

  Future<void> _handleClassicBack(PlayerNotifier notifier) async {
    final consumed = await notifier.handleBackNavigation();
    if (!mounted || consumed) {
      return;
    }
    final l10n = AppLocalizations.of(context);
    final quit = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text(l10n.playerQuitTitle),
        content: Text(l10n.playerQuitMessage),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(ctx).pop(false),
            child: Text(l10n.commonCancel),
          ),
          FilledButton(
            onPressed: () => Navigator.of(ctx).pop(true),
            child: Text(l10n.commonConfirm),
          ),
        ],
      ),
    );
    if (quit == true && mounted) {
      _exit();
    }
  }

  void _exit() {
    _hideTimer?.cancel();
    _hideTimer = null;
    // 先截断音频再离页：pop 动画期间引擎可能还派发新声音（见 muteAudio）。
    ref.read(playerProvider.notifier).muteAudio();
    unawaited(leavePlayer());
    unawaited(restoreSystemUi());
    context.pop();
  }

  Future<void> _editBuexMessage() async {
    final l10n = AppLocalizations.of(context);
    final controller = TextEditingController();
    final result = await showDialog<String>(
      context: context,
      builder: (dialogContext) => AlertDialog(
        title: Text(l10n.buexEditMessage),
        content: TextField(
          controller: controller,
          autofocus: true,
          maxLines: 4,
          decoration: InputDecoration(hintText: l10n.buexEditHint),
        ),
        actions: <Widget>[
          TextButton(
            onPressed: () => Navigator.of(dialogContext).pop(),
            child: Text(l10n.commonCancel),
          ),
          FilledButton(
            onPressed: () => Navigator.of(dialogContext).pop(controller.text),
            child: Text(l10n.commonConfirm),
          ),
        ],
      ),
    );
    controller.dispose();
    if (result != null && mounted) {
      await ref.read(playerProvider.notifier).submitName(result);
    }
  }

  /// 宿主兜底存档/读档面板。
  ///
  /// 只在"引擎没有原版存档界面"时使用：本作（TMR-Hiro）的存读档由引擎按
  /// sys_save_base/sys_load_base 与 [SAVE]/[LOAD] 布局自绘（含缩略图、页签、
  /// 自动存档/删档按钮），宿主动作 save/load 已经不再触发这里。保留它是因为
  /// 其它品牌（如 Bishop Ancient）仍然只有这套兜底面板。
  Future<void> _showSlots({
    required bool saveMode,
    bool engineRequested = false,
  }) async {
    final session = ref.read(playerSessionServiceProvider);
    if (session == null) {
      return;
    }
    final l10n = AppLocalizations.of(context);
    final slots = await session.slots();
    if (!mounted) {
      return;
    }
    // Prefetch thumbnails once per dialog (not per rebuild): a failed or
    // empty preview resolves to null and the card keeps its text layout.
    final previews = <int, Future<ui.Image?>>{};
    for (final slot in slots.where((s) => s.exists)) {
      previews[slot.index] = session.slotPreview(slot.index).then((preview) async {
        if (preview.width <= 0 ||
            preview.height <= 0 ||
            preview.pixels.length < preview.width * preview.height * 4) {
          return null;
        }
        try {
          return await decodeRgbaImage(
              preview.pixels, preview.width, preview.height);
        } catch (_) {
          return null;
        }
      }).catchError((_) => null);
    }
    final picked = await showDialog<int>(
      context: context,
      builder: (dialogContext) {
        return AlertDialog(
          title: Text(saveMode ? l10n.playerSave : l10n.playerLoad),
          content: SizedBox(
            width: 560,
            height: 420,
            child: GridView.builder(
              gridDelegate: const SliverGridDelegateWithFixedCrossAxisCount(
                crossAxisCount: 2,
                mainAxisExtent: 96,
                crossAxisSpacing: 8,
                mainAxisSpacing: 8,
              ),
              itemCount: slots.length,
              itemBuilder: (context, index) {
                final slot = slots[index];
                final enabled = saveMode || slot.exists;
                return Card(
                  margin: EdgeInsets.zero,
                  child: InkWell(
                    onTap: enabled
                        ? () => Navigator.of(dialogContext).pop(slot.index)
                        : null,
                    child: Padding(
                      padding: const EdgeInsets.all(10),
                      child: Row(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: <Widget>[
                          FutureBuilder<ui.Image?>(
                            future: previews[slot.index],
                            builder: (context, snapshot) {
                              final thumb = snapshot.data;
                              if (thumb == null) {
                                return const SizedBox(
                                  width: 56,
                                  height: 76,
                                  child: Icon(Icons.photo_outlined),
                                );
                              }
                              return ClipRRect(
                                borderRadius: BorderRadius.circular(4),
                                child: RawImage(
                                  image: thumb,
                                  width: 56,
                                  height: 76,
                                  fit: BoxFit.cover,
                                ),
                              );
                            },
                          ),
                          const SizedBox(width: 10),
                          Expanded(
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: <Widget>[
                                Text(
                            // 序号用列表位置而不是 slot.index：各品牌引擎的槽位号
                            // 起始值不一致（有的 0 起、有的 1 起），直接 +1 显示会
                            // 差一位；列表位置永远是从 1 开始的连续编号。
                            l10n.playerSlotLabel(
                              index + 1,
                              slot.exists ? slot.title : l10n.playerSlotEmpty,
                            ),
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: Theme.of(context).textTheme.titleSmall,
                          ),
                          const SizedBox(height: 4),
                          Text(
                            slot.exists ? slot.savedAt : '',
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: Theme.of(context).textTheme.bodySmall,
                          ),
                          const SizedBox(height: 2),
                          Text(
                            slot.exists ? slot.summary : '',
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: Theme.of(context).textTheme.bodySmall,
                                  ),
                                ],
                              ),
                            ),
                          ],
                        ),
                      ),
                    ),
                  );
              },
            ),
          ),
          actions: <Widget>[
            TextButton(
              onPressed: () => Navigator.of(dialogContext).pop(),
              child: Text(l10n.commonCancel),
            ),
          ],
        );
      },
    );
    if (picked == null) {
      if (engineRequested && mounted) {
        // The engine keeps the caller waiting until the slot panel closes.
        await ref.read(playerProvider.notifier).rightClickAt(-1, -1);
      }
      return;
    }
    if (saveMode) {
      final saved = await ref
          .read(playerProvider.notifier)
          .saveSlot(picked, title: l10n.playerSlotSaveTitle);
      if (!saved && mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(content: Text(l10n.commonError)),
        );
      }
    } else {
      await ref.read(playerProvider.notifier).loadSlot(picked);
    }
  }

  Widget _buildControls(PlayerNotifier notifier) {
    final auto = ref.watch(playerProvider.select((value) => value.auto));
    final skip = ref.watch(playerProvider.select((value) => value.skip));
    return PlayerControls(
      auto: auto,
      skip: skip,
      onAuto: notifier.setAuto,
      onSkip: notifier.setSkip,
      onMenu: () => notifier.sendKey(27),
      onExit: _exit,
      landscape: _landscape,
      onToggleOrientation: _toggleOrientation,
    );
  }

  /// 竖屏下的布局。
  ///
  /// 竖屏不是默认游玩姿态（进游戏即横屏），这里保持"画面上、工具条下"的
  /// 常驻布局：竖屏画面窄，工具条叠上去会挡住引擎底部对话框的大半。
  Widget _portraitBody(Widget stage, Widget controls) {
    return SafeArea(
      child: Column(
        children: <Widget>[
          Expanded(child: stage),
          controls,
        ],
      ),
    );
  }

  Widget _landscapeBody(Widget stage, Widget controls) {
    final engineWidth =
        ref.watch(playerProvider.select((value) => value.width));
    final engineHeight =
        ref.watch(playerProvider.select((value) => value.height));
    return LayoutBuilder(
      builder: (context, constraints) {
        final ratio = engineWidth > 0 && engineHeight > 0
            ? engineWidth / engineHeight
            : 16 / 9;
        var pictureWidth = constraints.maxWidth;
        var pictureHeight = pictureWidth / ratio;
        if (pictureHeight > constraints.maxHeight) {
          pictureHeight = constraints.maxHeight;
          pictureWidth = pictureHeight * ratio;
        }
        final side = (constraints.maxWidth - pictureWidth) / 2;
        // 边缘呼出热区始终启用：它只覆盖画面之外的左右黑边，不会与画面内的
        // 引擎自绘按钮重叠，是玩家呼出宿主工具条/退出入口的可靠途径。
        // （历史实现曾把热区宽度兜底成 32px 叠进画面，才会抢走引擎按钮的
        // 点击；现在的宽度就是真实黑边宽度，side 为 0 时自然关闭。）
        final double hotWidth = side > 0 ? side : 0;
        return Stack(
          children: <Widget>[
            Positioned.fill(child: stage),
            // 宽度为 0 的 Positioned 不参与命中测试，等价于关掉这条热区。
            if (hotWidth > 0)
              Positioned(
                left: 0,
                top: 0,
                bottom: 0,
                width: hotWidth,
                child: GestureDetector(
                  behavior: HitTestBehavior.opaque,
                  onTap: _toggleToolbar,
                ),
              ),
            if (hotWidth > 0)
              Positioned(
                right: 0,
                top: 0,
                bottom: 0,
                width: hotWidth,
                child: GestureDetector(
                  behavior: HitTestBehavior.opaque,
                  onTap: _toggleToolbar,
                ),
              ),
            // 工具条常驻在树里只挪位置（不再 if 增删）：显隐由弹簧值驱动
            // 下移量，增删节点的同时做位移动画会闪烁。工具条高约 68dp，
            // 下移 88dp 可完全沉出屏幕；弹簧过冲时值 >1 会自然上弹一点。
            Positioned(
              left: 0,
              right: 0,
              bottom: 0,
              child: AnimatedBuilder(
                animation: _toolbarAnim,
                builder: (context, child) {
                  final value = _toolbarAnim.value;
                  return IgnorePointer(
                    ignoring: value < 0.6,
                    child: Transform.translate(
                      offset: Offset(0, (1 - value) * 88),
                      child: child,
                    ),
                  );
                },
                child: Listener(
                  behavior: HitTestBehavior.opaque,
                  onPointerDown: (_) {
                    _scheduleHide();
                  },
                  child: controls,
                ),
              ),
            ),
          ],
        );
      },
    );
  }

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    ref.listen(
      playerProvider.select((value) => value.error),
      (previous, next) {
        if (next != null && next != previous && context.mounted) {
          ScaffoldMessenger.of(context).showSnackBar(
            SnackBar(content: Text(next)),
          );
        }
      },
    );
    // 引擎要打开 Flutter 设置（标题/游戏菜单的"環境設定"）或退出播放页时，
    // 只能发一个宿主动作；路由属于页面层，在播放页收口。
    ref.listen(
      playerProvider.select((value) => value.hostRequestSerial),
      (previous, next) {
        if (next == previous) {
          return;
        }
        final request = ref.read(playerProvider).hostRequest;
        if (!context.mounted) {
          return;
        }
        // 脚本 #Run 的链接请求：原引擎用 ShellExecute 开浏览器，这里在 switch
        // 之前拦截 url: 前缀的请求，交给系统浏览器打开，不要落到界面动作分支。
        if (request.startsWith('url:')) {
          unawaited(openExternalUrl(request.substring(4)));
          return;
        }
        if (request.startsWith('file:')) {
          unawaited(openGameFile(request.substring(5)));
          return;
        }
        if (request.startsWith('share:')) {
          final share = jsonDecode(request.substring(6));
          if (share case {'path': final String path, 'text': final String text}) {
            unawaited(shareGameCapture(path, text));
          }
          return;
        }
        switch (request) {
          case 'settings':
            // classic 的设置由引擎自绘（openPanel("settings")），推入 shell 的 /settings
            // 会把带底栏的设置页叠在播放页上并在后台继续跑脚本。
            if (!ref.read(playerProvider.notifier).isKaguyaClassic) {
              context.push('/settings');
            }
          case 'fullscreen:on':
            if (isMobilePlatform) {
              unawaited(enterPlayerLandscape());
            }
          case 'fullscreen:off':
            if (isMobilePlatform) {
              unawaited(restoreSystemUi());
            }
          case 'exit':
            // The engine's own quit entries (title 「終了」, menu
            // 「ゲーム終了」, SORETUMA's EXIT command) all end as this
            // request: the host closes the playback page. The engine has
            // already flushed save00 and stopped its audio.
            _exit();
          // The engine's own strip buttons already flipped their local
          // flag before sending the request, so the request names the
          // TARGET value. Treating it as a toggle here would flip twice and
          // leave the engine and the toolbar out of step.
          case 'auto:on':
            ref.read(playerProvider.notifier).setAuto(true);
          case 'auto:off':
            ref.read(playerProvider.notifier).setAuto(false);
          case 'skip:on':
            ref.read(playerProvider.notifier).setSkip(true);
          case 'skip:off':
            ref.read(playerProvider.notifier).setSkip(false);
          // Legacy hosts/engines sent the bare name; keep it working.
          case 'auto':
            {
              final current = ref.read(playerProvider).auto;
              ref.read(playerProvider.notifier).setAuto(!current);
            }
          case 'skip':
            {
              final current = ref.read(playerProvider).skip;
              ref.read(playerProvider.notifier).setSkip(!current);
            }
          case 'backlog':
            final notifier = ref.read(playerProvider.notifier);
            if (!notifier.isSiglus) notifier.openBacklog();
          case 'edit_message':
            unawaited(_editBuexMessage());
          // 存档/读档界面由引擎自绘（sys_save_base + sys_save_button，与原版
          // 同一套布局与缩略图）。宿主只在"引擎明确不画对话框"的作品上才需要
          // 自己的面板：engineMessageWindow 为真表示该品牌的所有界面都由引擎
          // 绘制，此时叠一层 Flutter 面板会盖住原版界面（甚至重复存档）。
          case 'save':
            // Siglus 的回退菜单（作品未配置 SAVE_SCENE）也会在对话窗可见时
            // 发 HostRequest="save"：engineMessageWindow 为真只说明引擎画了
            // 对白框，不代表它画了存档界面，不能再把宿主槽位面板挡掉，
            // 否则脚本停在 waitModal、玩家看不到任何存档界面。配置了
            // SAVE_SCENE 的作品走脚本场景，根本不会发这个请求。
            if (!ref.read(playerProvider).engineMessageWindow ||
                ref.read(playerProvider.notifier).isSiglus) {
              unawaited(_showSlots(
                saveMode: true,
                engineRequested: ref.read(playerProvider.notifier).isSiglus,
              ));
            }
          case 'load':
            if (!ref.read(playerProvider).engineMessageWindow ||
                ref.read(playerProvider.notifier).isSiglus) {
              unawaited(_showSlots(
                saveMode: false,
                engineRequested: ref.read(playerProvider.notifier).isSiglus,
              ));
            }
          // FVP 的 LoadFile/SaveFile 是请求型宿主动作：Go 侧登记请求并
          // breakAll，脚本停在原地等宿主存读盘面板关闭。engineRequested
          // 让玩家取消面板时发一次右键把引擎放行（与 Siglus 兜底菜单同一
          // 用途，见 _showSlots 的注释）。
          case 'loadFile':
            unawaited(_showSlots(saveMode: false, engineRequested: true));
          case 'saveFile':
            unawaited(_showSlots(saveMode: true, engineRequested: true));
          // FVP 的 TitleMenu 在 Go 侧是空操作语义：标题界面由引擎自绘，
          // 宿主不路由、不弹层。显式忽略，避免落到未知分支。
          case 'title':
            break;
        }
      },
    );
    ref.listen<PlayerSessionService?>(
      playerSessionServiceProvider,
      (previous, next) {
        if (next != null && previous == null) {
          final settings =
              ref.read(appSettingsProvider).valueOrDefault;
          next.setShowMessageFrame(settings.showMessageFrame);
        }
      },
    );
    // 会话已存在时玩家改设置，也要把开关推给引擎（否则要退出重进才生效）。
    // 这条监听放在播放页而不是设置层：设置层 import 播放层会让两个 feature
    // 形成环，而且引擎没跑时这次调用本来就没有意义。
    ref.listen(
      appSettingsProvider.select(
        (value) => value.valueOrDefault.showMessageFrame,
      ),
      (previous, next) {
        if (previous == next) {
          return;
        }
        final session = ref.read(playerSessionServiceProvider);
        if (session != null) {
          session.setShowMessageFrame(next);
        }
      },
    );
    // 横屏时底部工具条是叠在画面上的（68dp 高）。标题菜单和对话框正文都在
    // 画面下沿——标题按钮的 y=660..700、正文到 706——工具条会把它们整段盖住。
    // 进入标题/播片时立即收起工具条，让引擎自己的画面优先；玩家仍可点屏幕
    // 左右边缘把它临时呼出。引擎自绘消息框（BDT/manin）同样占据 360..480，
    // 且框內已经有 SAVE/LOAD/SKIP/AUTO/LOG/SYS，这里也必须收起，否则会盖住
    // 对话框和工具按钮。
    ref.listen(
      playerProvider.select((value) =>
          value.titleMenu.isNotEmpty ||
          value.moviePath.isNotEmpty ||
          value.engineMessageWindow),
      (previous, next) {
        if (!next || previous == next || !_landscape) {
          return;
        }
        _hideTimer?.cancel();
        if (!mounted || !_toolbarVisible) {
          return;
        }
        WidgetsBinding.instance.addPostFrameCallback((_) {
          if (mounted && _toolbarVisible) {
            _setToolbarVisible(false);
          }
        });
      },
    );
    final ready = ref.watch(playerProvider.select((value) => value.ready));
    final error = ref.watch(playerProvider.select((value) => value.error));
    final nativeEngineUnavailable = ref.watch(
      playerProvider.select((value) => value.nativeEngineUnavailable),
    );
    final notifier = ref.read(playerProvider.notifier);
    final stage = ready
        ? PlayerStage(
            notifier: notifier,
            onExit: _exit,
          )
        : error != null
            ? _ErrorView(
                l10n: l10n,
                message: error,
                title: nativeEngineUnavailable
                    ? l10n.playerNativeEngineUnavailable
                    : l10n.commonError,
                onRetry: _start,
                onBack: _exit,
              )
            : _Loading(l10n: l10n);
    final controls = _buildControls(notifier);
    return PopScope(
      // classic 面板开着时系统返回先关引擎面板，而不是直接 pop 退出游戏。
      canPop: !notifier.isKaguyaClassic,
      onPopInvokedWithResult: (didPop, result) {
        if (didPop) {
          // 系统返回直接 pop（非 classic 走 canPop=true）：趁页面还挂着
          // 先截断音频，不等 provider 销毁（见 PlayerNotifier.muteAudio）。
          try {
            ref.read(playerProvider.notifier).muteAudio();
          } catch (_) {
            // 已卸载时 dispose 里的兜底停止仍然生效。
          }
          return;
        }
        unawaited(_handleClassicBack(notifier));
      },
      child: Scaffold(
        backgroundColor: const Color(0xFF000000),
        body: _landscape
            ? _landscapeBody(stage, controls)
            : _portraitBody(stage, controls),
      ),
    );
  }
}

class _Loading extends StatelessWidget {
  final AppLocalizations l10n;

  const _Loading({required this.l10n});

  @override
  Widget build(BuildContext context) {
    return Center(
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: <Widget>[
          KizunaLoadingIndicator(semanticsLabel: l10n.commonLoading),
          const SizedBox(height: 12),
          Text(
            l10n.commonLoading,
            style: const TextStyle(color: Color(0xFFFFFFFF)),
          ),
        ],
      ),
    );
  }
}

class _ErrorView extends StatelessWidget {
  final AppLocalizations l10n;
  final String message;
  final String title;
  final VoidCallback onRetry;
  final VoidCallback onBack;

  const _ErrorView({
    required this.l10n,
    required this.message,
    required this.title,
    required this.onRetry,
    required this.onBack,
  });

  @override
  Widget build(BuildContext context) {
    return Center(
      child: Padding(
        padding: const EdgeInsets.all(24),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: <Widget>[
            Text(
              title,
              style: const TextStyle(
                color: Color(0xFFFFFFFF),
                fontSize: 18,
                fontWeight: FontWeight.w600,
              ),
            ),
            const SizedBox(height: 12),
            Text(
              message,
              textAlign: TextAlign.center,
              style: const TextStyle(color: Color(0xFFB0B0B0), fontSize: 13),
            ),
            const SizedBox(height: 20),
            Row(
              mainAxisSize: MainAxisSize.min,
              children: <Widget>[
                TextButton(
                  onPressed: onBack,
                  child: Text(l10n.commonBack),
                ),
                const SizedBox(width: 12),
                FilledButton(
                  onPressed: onRetry,
                  child: Text(l10n.commonRetry),
                ),
              ],
            ),
          ],
        ),
      ),
    );
  }
}

class _RealAudioAdapter implements GameAudio, SaveAudioPositions, PlatformFileAudio {
  final audio_core.GameAudio _inner;

  _RealAudioAdapter(this._inner);

  @override
  set preferPlatformFiles(bool value) => _inner.preferPlatformFiles = value;

  @override
  Future<void> dispatchEvent(AudioEvent event, {bool explicitStart = false}) =>
      _inner.dispatchEvent(event, explicitStart: explicitStart);

  @override
  List<EngineAudioPosition> snapshotPositions() => _inner.snapshotPositions();

  // 全局实例要跨页面复用（SoLoud 初始化与解码缓存很贵），但它此刻播放的是
  // 上一局的声音：离开播放页必须停掉，否则 BGM 会一直响在游戏列表上。
  @override
  Future<void> dispose() => _inner.stopAll();
}
