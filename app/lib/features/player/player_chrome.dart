import 'dart:async';

import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:kizuna_engine/l10n/app_localizations.dart';

import '../../core/bridge/engine_bridge.dart';
import 'backlog_view.dart';
import 'choices_overlay.dart';
import 'frame_painter.dart';
import 'message_box.dart';
import 'name_dialog.dart';
import 'movie_layer.dart';
import 'player_notifier.dart';
import 'title_layer.dart';
import 'select_overlay.dart';
import 'siglus_menu_labels.dart';

/// 舞台层是否应停止转发点击。
///
/// 判据只有一条：宿主的某一层**正在渲染并且自己接管命中**。抽成顶层函数是
/// 为了让这条规则可以被单元测试钉住：引擎自绘品牌（dxlib）的每一层都返回
/// SizedBox.shrink，因此这里必须为 false，否则引擎自绘的主界面与菜单会
/// 全部点不动（历史回归点）。
///
/// [PlayerState] 里的字段与各 Layer 的渲染条件一一对应：
///   - MapLayer/SelectLayer/ChoicesLayer 只在 !engineMessageWindow 时渲染；
///   - TitleLayer 在 engineDrawn 时渲染为空；
///   - MovieGate 对所有品牌都渲染。
bool stageOverlayActive(PlayerState value, {required bool engineDrawn}) {
  return (!value.engineMessageWindow &&
          (value.selectItems.isNotEmpty ||
              value.mapButtons.isNotEmpty ||
              value.mapMask.has ||
              value.choices.isNotEmpty)) ||
      (!engineDrawn && value.titleMenu.isNotEmpty) ||
      value.moviePath.isNotEmpty;
}

/// Maps a logical key to a Win32 virtual-key code (0..255 range the Go host
/// accepts), or null when the key has no VK. Letters/digits come from
/// [LogicalKeyboardKey.keyLabel]; numpad is matched first because its labels
/// collide with the main-row digits.
int? vkForKey(LogicalKeyboardKey logical) {
  final mapped = switch (logical) {
    LogicalKeyboardKey.numpad0 => 0x60,
    LogicalKeyboardKey.numpad1 => 0x61,
    LogicalKeyboardKey.numpad2 => 0x62,
    LogicalKeyboardKey.numpad3 => 0x63,
    LogicalKeyboardKey.numpad4 => 0x64,
    LogicalKeyboardKey.numpad5 => 0x65,
    LogicalKeyboardKey.numpad6 => 0x66,
    LogicalKeyboardKey.numpad7 => 0x67,
    LogicalKeyboardKey.numpad8 => 0x68,
    LogicalKeyboardKey.numpad9 => 0x69,
    LogicalKeyboardKey.numpadMultiply => 0x6A,
    LogicalKeyboardKey.numpadAdd => 0x6B,
    // VK 0x6C (numpad separator) has no LogicalKeyboardKey in this Flutter
    // version; the physical key arrives as numpadDecimal on most layouts.
    LogicalKeyboardKey.numpadSubtract => 0x6D,
    LogicalKeyboardKey.numpadDecimal => 0x6E,
    LogicalKeyboardKey.numpadDivide => 0x6F,
    LogicalKeyboardKey.numpadEnter => 0x0D,
    LogicalKeyboardKey.f1 => 0x70,
    LogicalKeyboardKey.f2 => 0x71,
    LogicalKeyboardKey.f3 => 0x72,
    LogicalKeyboardKey.f4 => 0x73,
    LogicalKeyboardKey.f5 => 0x74,
    LogicalKeyboardKey.f6 => 0x75,
    LogicalKeyboardKey.f7 => 0x76,
    LogicalKeyboardKey.f8 => 0x77,
    LogicalKeyboardKey.f9 => 0x78,
    LogicalKeyboardKey.f10 => 0x79,
    LogicalKeyboardKey.f11 => 0x7A,
    LogicalKeyboardKey.f12 => 0x7B,
    LogicalKeyboardKey.tab => 0x09,
    LogicalKeyboardKey.home => 0x24,
    LogicalKeyboardKey.end => 0x23,
    LogicalKeyboardKey.pageUp => 0x21,
    LogicalKeyboardKey.pageDown => 0x22,
    LogicalKeyboardKey.insert => 0x2D,
    LogicalKeyboardKey.delete => 0x2E,
    LogicalKeyboardKey.space => 0x20,
    LogicalKeyboardKey.enter => 0x0D,
    LogicalKeyboardKey.escape => 0x1B,
    LogicalKeyboardKey.arrowUp => 0x26,
    LogicalKeyboardKey.arrowDown => 0x28,
    LogicalKeyboardKey.arrowLeft => 0x25,
    LogicalKeyboardKey.arrowRight => 0x27,
    LogicalKeyboardKey.backspace => 0x08,
    LogicalKeyboardKey.shiftLeft || LogicalKeyboardKey.shiftRight => 0x10,
    LogicalKeyboardKey.controlLeft || LogicalKeyboardKey.controlRight => 0x11,
    LogicalKeyboardKey.altLeft || LogicalKeyboardKey.altRight => 0x12,
    LogicalKeyboardKey.metaLeft => 0x5B,
    LogicalKeyboardKey.metaRight => 0x5C,
    LogicalKeyboardKey.capsLock => 0x14,
    LogicalKeyboardKey.semicolon => 0xBA,
    LogicalKeyboardKey.equal => 0xBB,
    LogicalKeyboardKey.comma => 0xBC,
    LogicalKeyboardKey.minus => 0xBD,
    LogicalKeyboardKey.period => 0xBE,
    LogicalKeyboardKey.slash => 0xBF,
    LogicalKeyboardKey.backquote => 0xC0,
    LogicalKeyboardKey.bracketLeft => 0xDB,
    LogicalKeyboardKey.backslash => 0xDC,
    LogicalKeyboardKey.bracketRight => 0xDD,
    LogicalKeyboardKey.quote => 0xDE,
    _ => null,
  };
  if (mapped != null) {
    return mapped;
  }
  final label = logical.keyLabel;
  if (label.length == 1) {
    final c = label.codeUnitAt(0);
    if (c >= 0x41 && c <= 0x5A) return c;
    if (c >= 0x61 && c <= 0x7A) return c - 0x20;
    if (c >= 0x30 && c <= 0x39) return c;
  }
  return null;
}

class PlayerStage extends ConsumerStatefulWidget {
  final PlayerNotifier notifier;
  /// 主界面只剩"退出"需要页面层处理：读档/鉴赏/设置在引擎内部完成，
  /// 播放层不需要知道宿主路由树。
  final VoidCallback onExit;

  const PlayerStage({
    super.key,
    required this.notifier,
    required this.onExit,
  });

  @override
  ConsumerState<PlayerStage> createState() => _PlayerStageState();
}

class _PlayerStageState extends ConsumerState<PlayerStage> {
  int? _pressPointer;
  Offset _pressDownAt = Offset.zero;
  bool _dragging = false;

  @override
  void dispose() {
    if (_pressPointer != null &&
        (widget.notifier.isSiglus || widget.notifier.isKaguya)) {
      unawaited(widget.notifier.cancelPointerPress());
    }
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final notifier = widget.notifier;
    final width = ref.watch(playerProvider.select((value) => value.width));
    final height =
        ref.watch(playerProvider.select((value) => value.height));
    final backlogActive =
        ref.watch(playerProvider.select((value) =>
            value.backlogActive &&
                (!notifier.isSiglus && !value.engineMessageWindow))) &&
        !notifier.engineDrawnUi && !notifier.isKaguya;

    // overlayActive 的语义只有一条：**宿主的某一层正在渲染，并且自己接管点击**
    // （它自己会命中目标并回传引擎）。只有这种情况下舞台层才要停手，否则会一次
    // 点击两处生效。
    //
    // 引擎自绘品牌（TMR-Hiro / dxlib）把对话框、工具条、选项菜单、标题菜单、
    // 存读档/设置/回想、鉴赏页全部画进帧位图；宿主对应的几层都返回
    // SizedBox.shrink（见各 Layer 的 engineDrawn 分支），没有任何覆盖层能
    // 接管命中。此时舞台层**必须**照常转发点击，否则引擎自绘的按钮全部失效——
    // 这正是主界面/菜单点不动的根因。
    final overlayActive = ref.watch(
      playerProvider.select((value) {
        if (notifier.isKaguya) {
          // 引擎自绘 prompt（enginePrompt）的按钮画在帧里，必须由舞台 Pointer 命中；
          // 只有 Flutter 自己的 NameDialog/AlertDialog 接管点击时才屏蔽舞台。
          return value.moviePath.isNotEmpty ||
              (value.awaitingName && !value.enginePrompt) ||
              value.finished ||
              value.faulted;
        }
        return stageOverlayActive(
          value,
          engineDrawn: notifier.engineDrawnUi || notifier.isKaguya,
        );
      }),
    ) || backlogActive;
    final hideNativeCursor = ref.watch(
      playerProvider.select((value) => value.nativeCursorHidden),
    );
    return LayoutBuilder(
      builder: (context, constraints) {
        final ratio = width > 0 && height > 0 ? width / height : 16 / 9;
        var pictureWidth = constraints.maxWidth;
        var pictureHeight = pictureWidth / ratio;
        if (pictureHeight > constraints.maxHeight) {
          pictureHeight = constraints.maxHeight;
          pictureWidth = pictureHeight * ratio;
        }
        final side = (constraints.maxWidth - pictureWidth) / 2;
        final top = (constraints.maxHeight - pictureHeight) / 2;
        int engineX(double dx) {
          if (width <= 0 || pictureWidth <= 0) {
            return -1;
          }
          final value = ((dx - side) * width / pictureWidth).floor();
          return value >= 0 && value < width ? value : -1;
        }

        int engineY(double dy) {
          if (height <= 0 || pictureHeight <= 0) {
            return -1;
          }
          final value = ((dy - top) * height / pictureHeight).floor();
          return value >= 0 && value < height ? value : -1;
        }

        // Press fires immediately on pointer-down and release on pointer-up
        // (Go decides the button on release). This replaces the old
        // 600ms/36px tap fusion, which delayed every press until lift and
        // could lose it entirely when the pan recogniser won the arena.
        // Dragging still goes through the pan recogniser below (pointer
        // op 6 for backlog/BGV scrolling); the press already sent is
        // ignored by Go's scroll compensation.
        void releaseAt(Offset position) {
          final x = engineX(position.dx);
          final y = engineY(position.dy);
          if ((x < 0 || y < 0) && !notifier.isSiglus) {
            if (notifier.isKaguya) {
              notifier.cancelPointerPress();
              return;
            }
            notifier.release();
            return;
          }
          notifier.release(x: x, y: y);
        }

        // 拖动期间必须停止发送 hover：引擎用"上一次指针 y"计算拖动位移，
        // 同一坐标的 hover 会先把 lastDragY 更新到目标位置，拖动增量恒为 0，
        // 表现为"拖了但界面不动"。
        void moveTo(Offset position) {
          if (overlayActive || _dragging) {
            return;
          }
          final x = engineX(position.dx);
          final y = engineY(position.dy);
          notifier.hover(x, y);
        }

        // Only one pointer owns the engine's left button. Keep that owner
        // across layout rebuilds so the pending release still reaches Go.
        final stage = Listener(
          onPointerDown: (event) {
            if (_pressPointer != null ||
                overlayActive ||
                (event.kind == PointerDeviceKind.mouse &&
                    event.buttons & kPrimaryButton == 0)) {
              return;
            }
            final x = engineX(event.localPosition.dx);
            final y = engineY(event.localPosition.dy);
            if (x < 0 || y < 0) {
              return;
            }
            _pressPointer = event.pointer;
            _pressDownAt = event.localPosition;
            notifier.press(x, y);
          },
          onPointerUp: (event) {
            if (event.pointer != _pressPointer) {
              return;
            }
            _pressPointer = null;
            if (overlayActive) {
              if (notifier.isSiglus || notifier.isXSystem35 || notifier.isKaguya) {
                notifier.cancelPointerPress();
              }
            } else if (!notifier.isKaguya || _dragging) {
              // Siglus scripts keep polling the last pointer position after
              // release. A synthetic leave would dismiss hover menus.
              releaseAt(event.localPosition);
            }
          },
          onPointerCancel: (event) {
            if (event.pointer != _pressPointer) {
              return;
            }
            _pressPointer = null;
            if (notifier.isSiglus || notifier.isXSystem35 || notifier.isKaguya) {
              notifier.cancelPointerPress();
            } else if (!overlayActive) {
              releaseAt(_pressDownAt);
            }
          },
          onPointerSignal: (event) {
            if (overlayActive) {
              return;
            }
            if (event is PointerScrollEvent) {
              // 滚轮事件本身没有坐标，引擎靠"最后一次指针位置"判断滚哪一栏，
              // 所以这里把指针位置一起带上（引擎侧会先补一次 move）。
              final delta = event.scrollDelta.dy > 0 ? 1 : -1;
              final x = engineX(event.localPosition.dx);
              final y = engineY(event.localPosition.dy);
              if (x < 0 || y < 0) {
                notifier.wheel(delta);
              } else {
                notifier.wheel(delta, x: x, y: y);
              }
            }
          },
          onPointerMove: (event) {
            if (_pressPointer == null || _pressPointer == event.pointer) {
              moveTo(event.localPosition);
            }
          },
          onPointerHover: (event) {
            moveTo(event.localPosition);
          },
          child: Focus(
            autofocus: true,
            onKeyEvent: (node, event) {
              final logical = event.logicalKey;
              final vk = vkForKey(logical);
              if (event is KeyUpEvent) {
                // Key-up is sent on the playback channel with the 0x10000
                // flag (the existing Go convention, previously only used
                // for modifiers). The legacy channel has no key-up, so it
                // stays ignored there.
                if (vk != null && notifier.usesNativeKeys) {
                  unawaited(notifier.sendKey(0x10000 | vk));
                  return KeyEventResult.handled;
                }
                return KeyEventResult.ignored;
              }
              if (event is! KeyDownEvent) {
                return KeyEventResult.ignored;
              }
              if (notifier.usesNativeKeys) {
                // A keyboard selection uses the engine's focus, not the
                // pointer position at the time of the last touch or hover.
                if (vk != null) {
                  notifier.sendKey(vk);
                  return KeyEventResult.handled;
                }
                return KeyEventResult.ignored;
              }
              // classic 键盘统一走 PressKey：Enter 不携带上次鼠标坐标避免误点按钮，
              // ESC 打开/关闭引擎系统菜单而不是切 hidden，方向键移动焦点而非弹历史。
              if (notifier.isKaguyaClassic) {
                if (logical == LogicalKeyboardKey.enter ||
                    logical == LogicalKeyboardKey.space) {
                  notifier.sendKey(13);
                  return KeyEventResult.handled;
                }
                if (logical == LogicalKeyboardKey.escape) {
                  notifier.sendKey(27);
                  return KeyEventResult.handled;
                }
                if (logical == LogicalKeyboardKey.arrowUp) {
                  notifier.sendKey(0x26);
                  return KeyEventResult.handled;
                }
                if (logical == LogicalKeyboardKey.arrowDown) {
                  notifier.sendKey(0x28);
                  return KeyEventResult.handled;
                }
              }
              // Legacy shortcuts keep their existing behaviour; every other
              // mapped key goes to Go as a plain VK code.
              if (logical == LogicalKeyboardKey.enter ||
                  logical == LogicalKeyboardKey.space) {
                notifier.tap();
                return KeyEventResult.handled;
              }
              if (logical == LogicalKeyboardKey.escape) {
                notifier.rightClick();
                return KeyEventResult.handled;
              }
              if (logical == LogicalKeyboardKey.arrowUp) {
                notifier.wheel(-1);
                return KeyEventResult.handled;
              }
              if (logical == LogicalKeyboardKey.arrowDown) {
                notifier.wheel(1);
                return KeyEventResult.handled;
              }
              if (vk != null) {
                notifier.sendKey(vk);
                return KeyEventResult.handled;
              }
              return KeyEventResult.ignored;
            },
            child: GestureDetector(
              behavior: HitTestBehavior.opaque,
              // A confirmed Kaguya tap is one engine event. The raw press
              // still supplies feedback and starts slider/log drags, but
              // a tap can advance even if that press never reached Go.
              onTapUp: notifier.isKaguya
                  ? (details) {
                      if (overlayActive) return;
                      final x = engineX(details.localPosition.dx);
                      final y = engineY(details.localPosition.dy);
                      if (x >= 0 && y >= 0) {
                        notifier.tapAt(x, y);
                      } else {
                        notifier.cancelPointerPress();
                      }
                    }
                  : null,
              // 触屏没有滚轮；把纵向拖动转成 pointer 子协议 6，由引擎决定
              // 滚回想/BGV，其它界面忽略。
              // 用 pan 而不是 vertical：emon 的设置界面音量滑杆是水平拖动，
              // vertical 识别器根本不会接受横向手势，滑杆就拖不动。pan 的
              // 方向由引擎按命中 sprite 决定（滑杆/回想/BGV）。
              onPanStart: (details) {
                if (overlayActive) {
                  return;
                }
                final x = engineX(details.localPosition.dx);
                final y = engineY(details.localPosition.dy);
                if (x < 0 || y < 0) {
                  return;
                }
                _dragging = true;
                notifier.drag(x, y);
              },
              onPanUpdate: (details) {
                if (overlayActive) {
                  return;
                }
                final x = engineX(details.localPosition.dx);
                final y = engineY(details.localPosition.dy);
                if (x < 0 || y < 0) {
                  return;
                }
                notifier.drag(x, y);
              },
              onPanEnd: (_) {
                _dragging = false;
              },
              onPanCancel: () {
                _dragging = false;
                if (notifier.isKaguyaClassic) {
                  notifier.cancelPointerPress();
                }
              },
              onSecondaryTapUp: (details) {
                if (overlayActive) {
                  return;
                }
                final x = engineX(details.localPosition.dx);
                final y = engineY(details.localPosition.dy);
                if (x >= 0 && y >= 0) {
                  notifier.rightClickAt(x, y);
                }
              },
              child: Container(
                color: const Color(0xFF000000),
                alignment: Alignment.center,
                child: AspectRatio(
                  aspectRatio: width > 0 && height > 0
                      ? width / height
                      : 16 / 9,
                  child: Stack(
                    children: <Widget>[
                      // 帧位图走 FrameBus（ValueNotifier），不走 playerProvider：
                      // 30fps 的帧更新只重建 FrameSourceView 这一个 widget，
                      // 不会像以前那样每次合成都在全局 state 上惊动所有订阅者。
                      Positioned.fill(
                        // 外字资产读取交给 notifier（它持有 bridge）；
                        // FrameView 按资产名缓存解码结果，不会反复解码。
                        child: FrameSourceView(
                          bus: notifier.frameBus,
                          loadGlyphImage: notifier.loadGlyphImage,
                          textureCache: notifier.drawListTextures,
                        ),
                      ),
                      MapLayer(notifier: notifier),
                      SelectLayer(notifier: notifier),
                      MessageLayer(notifier: notifier),
                      ChoicesLayer(notifier: notifier),
                      if (backlogActive)
                        BacklogLayer(notifier: notifier),
                      NameLayer(notifier: notifier),
                      // 主界面与影片是"引擎停在原地等宿主"的两种状态，
                      // 必须画在最上层：底下的对话框/选择层此时都不该出现。
                      TitleLayer(
                        notifier: notifier,
                        onExit: widget.onExit,
                        // The original title menu is the game's own bitmap
                        // sheet, and the engine already routes its clicks.
                        // The host layer only exists for the engines whose
                        // title is a semantic menu list.
                        engineDrawn: notifier.engineDrawnUi || notifier.isKaguya,
                      ),
                      MovieGate(notifier: notifier),
                      const EndLayer(),
                    ],
                  ),
                ),
              ),
            ),
          ),
        );
        if (!notifier.usesEngineCursor) return stage;
        return MouseRegion(
          cursor: hideNativeCursor && !overlayActive
              ? SystemMouseCursors.none
              : MouseCursor.defer,
          onExit: (_) {
            if (!overlayActive && !_dragging && _pressPointer == null) {
              unawaited(notifier.hover(-1, -1));
            }
          },
          child: stage,
        );
      },
    );
  }
}

class MapLayer extends ConsumerWidget {
  final PlayerNotifier notifier;

  const MapLayer({super.key, required this.notifier});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final buttons =
        ref.watch(playerProvider.select((value) => value.mapButtons));
    final mask =
        ref.watch(playerProvider.select((value) => value.mapMask));
    final width = ref.watch(playerProvider.select((value) => value.width));
    final height =
        ref.watch(playerProvider.select((value) => value.height));
    final active =
        ref.watch(playerProvider.select((value) => value.selectItems));
    if (active.isEmpty && buttons.isEmpty && !mask.has) {
      return const SizedBox.shrink();
    }
    if (ref.read(playerProvider.notifier).engineDrawnUi) {
      // The engine paints the map/selection itself; its click zones were
      // already captured by the stage gesture, so a host layer would only
      // steal the pointer.
      return const SizedBox.shrink();
    }
    if (width <= 0 || height <= 0) {
      return const SizedBox.shrink();
    }
    return Positioned.fill(
      child: LayoutBuilder(
        builder: (context, constraints) {
          final scale = constraints.maxWidth / width.toDouble();
          return MouseRegion(
            onHover: (event) {
              notifier.setHover(
                (event.localPosition.dx / scale).round(),
                (event.localPosition.dy / scale).round(),
              );
            },
            onExit: (_) {
              notifier.clearHover();
            },
            child: GestureDetector(
              behavior: HitTestBehavior.opaque,
              onTapDown: (details) {
                notifier.chooseMapPixel(
                  (details.localPosition.dx / scale).round(),
                  (details.localPosition.dy / scale).round(),
                );
              },
              child: Stack(
                children: <Widget>[
                  // 有图的按钮（KZK / 屈辱2 / 侵蝕 等）由引擎把卡面直接画进
                  // 帧位图，这里再描一圈半透明白框会和原版地图不一致；只有
                  // 没有图标的兜底地图（MapPrms / label scan 的行）才需要
                  // 用边框把可点区域提示出来。
                  // 有像素掩码的地图（学園2 的 map_hit）由地图底图本身
                  // 表现可点区域；再给每个地点描框会和原作画面不一致。
                  for (final button in buttons)
                    if (button.image.isEmpty && !mask.has)
                      Positioned(
                        left: button.x * scale,
                        top: button.y * scale,
                        width: (button.width <= 0 ? 1 : button.width) * scale,
                        height:
                            (button.height <= 0 ? 1 : button.height) * scale,
                        child: Container(
                          decoration: BoxDecoration(
                            border: Border.all(
                              color: const Color(0x33FFFFFF),
                            ),
                          ),
                        ),
                      ),
                ],
              ),
            ),
          );
        },
      ),
    );
  }
}

class SelectLayer extends ConsumerWidget {
  final PlayerNotifier notifier;

  const SelectLayer({super.key, required this.notifier});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final items =
        ref.watch(playerProvider.select((value) => value.selectItems));
    // 引擎自绘界面的品牌：selectItems 只是引擎给出的“可点区域”，
    // 画面已经画进帧位图，宿主不能再叠一层自己的列表。
    final engineWindow = ref.watch(
        playerProvider.select((value) => value.engineMessageWindow));
    if (items.isEmpty || engineWindow ||
        ref.read(playerProvider.notifier).engineDrawnUi) {
      return const SizedBox.shrink();
    }
    final frames =
        ref.watch(playerProvider.select((value) => value.selectFrames));
    final width = ref.watch(playerProvider.select((value) => value.width));
    final height =
        ref.watch(playerProvider.select((value) => value.height));
    return SelectOverlay(
      items: items,
      frames: frames,
      engineWidth: width,
      engineHeight: height,
      onPick: (x, y) => notifier.chooseMapPixel(x, y),
      onHover: (x, y) => notifier.setHover(x, y),
    );
  }
}

class MessageLayer extends ConsumerWidget {
  final PlayerNotifier notifier;

  const MessageLayer({super.key, required this.notifier});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    // 引擎会把消息窗口直接画进帧位图，此时再叠 Flutter 的 MessageBox 会
    // 出现两份对话框。用引擎上报的"这一帧已画"而不是仅看设置开关：
    // 没有 [message window] 配置的品牌仍然需要 Flutter 兜底。
    final engineWindow = ref.watch(
        playerProvider.select((value) => value.engineMessageWindow));
    // 脚本定义的界面（鉴赏/立绘/选择页）也由引擎画进帧位图；宿主的对话框叠上去
    // 会压在原版界面上，所以只要引擎在等界面输入或标题菜单开着就不画。
    // 标题菜单存在时引擎停在主界面，残留的对白不能压在标题图上。
    final onTitle = ref.watch(
        playerProvider.select((value) => value.titleMenu.isNotEmpty));
    // Siglus draws message text (and the name plate) into the frame runs;
    // showing the Flutter box too would render every line twice.
    final engineTextRuns = ref.watch(
        playerProvider.select((value) => value.engineTextRuns));
    if (engineWindow || onTitle || notifier.engineDrawnUi || engineTextRuns) {
      return const SizedBox.shrink();
    }
    final speaker =
        ref.watch(playerProvider.select((value) => value.speaker));
    final text = ref.watch(playerProvider.select((value) => value.text));
    final visible = ref.watch(
        playerProvider.select((value) => value.messageWindowVisible));
    if (text.isEmpty) {
      return const SizedBox.shrink();
    }
    return MessageBox(
      speaker: speaker,
      text: text,
      visible: visible,
    );
  }
}

class ChoicesLayer extends ConsumerWidget {
  final PlayerNotifier notifier;

  const ChoicesLayer({super.key, required this.notifier});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final choices =
        ref.watch(playerProvider.select((value) => value.choices));
    // 引擎自绘对话框的品牌（TMR-Hiro）把选项菜单也画在 sys_select 的
    // 三行图上（[SELECT] 的坐标），宿主再叠一列 Material 按钮会盖住原版
    // 菜单、位置也完全不同。此时点击仍走 Pointer，命中由引擎判定。
    final engineWindow = ref.watch(
        playerProvider.select((value) => value.engineMessageWindow));
    if (choices.isEmpty || engineWindow ||
        notifier.engineDrawnUi) {
      return const SizedBox.shrink();
    }
    return ChoicesOverlay(
      choices: choices,
      onChoose: (index) => notifier.choose(index),
    );
  }
}

class BacklogLayer extends ConsumerStatefulWidget {
  final PlayerNotifier notifier;

  const BacklogLayer({super.key, required this.notifier});

  @override
  ConsumerState<BacklogLayer> createState() => _BacklogLayerState();
}

class _BacklogLayerState extends ConsumerState<BacklogLayer> {
  late final Future<List<TextEntry>> _entries;

  @override
  void initState() {
    super.initState();
    _entries = widget.notifier.backlog();
  }

  @override
  Widget build(BuildContext context) {
    return FutureBuilder<List<TextEntry>>(
      future: _entries,
      builder: (context, snapshot) {
        return BacklogView(
          entries: snapshot.data ?? const <TextEntry>[],
          onClose: () {
            widget.notifier.exitBacklog();
          },
        );
      },
    );
  }
}

class NameLayer extends ConsumerWidget {
  final PlayerNotifier notifier;

  const NameLayer({super.key, required this.notifier});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final awaiting =
        ref.watch(playerProvider.select((value) => value.awaitingName));
    if (!awaiting) {
      return const SizedBox.shrink();
    }
    final hostDialog = ref.watch(playerProvider.select((value) => value.hostDialog));
    if (hostDialog != null && hostDialog.buttons.isNotEmpty) {
      final buttons = hostDialog.buttons;
      final l10n = AppLocalizations.of(context);
      final dismiss = buttons.firstWhere(
        (button) => button.id == 'cancel',
        orElse: () => buttons.last,
      );
      return Positioned.fill(
        child: Stack(
          fit: StackFit.expand,
          children: [
            const ModalBarrier(dismissible: false, color: Color(0x99000000)),
            Center(
              child: CallbackShortcuts(
                bindings: {
                  const SingleActivator(LogicalKeyboardKey.escape): () {
                    unawaited(
                      notifier.submitPromptButton(hostDialog.serial, dismiss.code),
                    );
                  },
                },
                child: AlertDialog(
                  key: ValueKey(hostDialog.serial),
                  title: hostDialog.title.isEmpty
                      ? null
                      : Text(notifier.isSiglus && buttons.any((button) => button.label.isNotEmpty)
                          ? siglusConfigTitle(l10n, hostDialog.title)
                          : hostDialog.title),
                  content: Text(hostDialog.prompt),
                  scrollable: true,
                  actions: [
                    for (var i = 0; i < buttons.length; i++)
                      TextButton(
                        autofocus: i + 1 == hostDialog.defaultButton,
                        onPressed: () =>
                            notifier.submitPromptButton(hostDialog.serial, buttons[i].code),
                        child: Text(
                          buttons[i].label.isNotEmpty
                              ? siglusConfigButton(l10n, buttons[i].label)
                              : switch (buttons[i].id) {
                                  'yes' => l10n.commonYes,
                                  'no' => l10n.commonNo,
                                  'cancel' => l10n.commonCancel,
                                  _ => l10n.commonConfirm,
                                },
                        ),
                      ),
                  ],
                ),
              ),
            ),
          ],
        ),
      );
    }
    final prompt =
        ref.watch(playerProvider.select((value) => value.namePrompt));
    final yesNo =
        ref.watch(playerProvider.select((value) => value.promptIsYesNo));
    final enginePrompt =
        ref.watch(playerProvider.select((value) => value.enginePrompt));
    final promptMaxLength =
        ref.watch(playerProvider.select((value) => value.promptMaxLength));
    final promptEdit =
        ref.watch(playerProvider.select((value) => value.promptEdit));
    if (enginePrompt) {
      // 对话框已经画进引擎帧。是/否直接点引擎自绘按钮；文字输入只留
      // 一个透明 IME 层，文字本身由引擎画，避免 Flutter 再盖一层。
      if (yesNo) {
        return const SizedBox.shrink();
      }
      return _EnginePromptKeyboard(
        // Engine-owned multistep prompts keep one modal open while changing
        // the active field. Never reuse the previous field's IME buffer.
        key: ValueKey<String>(prompt),
        notifier: notifier,
        maxLength: promptMaxLength,
        // 引擎里已有的名字：预填后玩家才能追加，而不是被第一次按键覆盖。
        initialText: promptEdit,
      );
    }
    final textDialog = notifier.isXSystem35 ? hostDialog : null;
    return NameDialog(
      key: textDialog == null ? null : ValueKey(textDialog.serial),
      prompt: textDialog?.title ?? prompt,
      maxLength: textDialog?.maxLength ?? promptMaxLength,
      onCancel: textDialog == null
          ? null
          : () => notifier.submitPromptButton(textDialog.serial, 2),
      initialText: promptEdit,
      // emon 的 GetYesNoMessage 也复用 AwaitName：直接给文本框会让玩家
      // 必须手打“はい”，而且回答会按字符串写进变量，脚本的 ==0 判断
      // 就不再可靠。是/否问题必须走 1/0 的 SubmitYesNo。
      yesNo: yesNo,
      onSubmit: (value) => notifier.submitName(value),
      onYesNo: (yes) => notifier.submitYesNo(yes),
    );
  }
}

class EndLayer extends ConsumerWidget {
  const EndLayer({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final finished =
        ref.watch(playerProvider.select((value) => value.finished));
    final faulted =
        ref.watch(playerProvider.select((value) => value.faulted));
    if (!finished && !faulted) {
      return const SizedBox.shrink();
    }
    final l10n = AppLocalizations.of(context);
    // faulted 只是一个 step：真正的原因（emecfg 缺失 / run failed 等）只在引擎
    // LastError 里，notifier 在终端 step 时已经拉进 state.faultReason。
    // 没有原因时显示通用说明而不是空白，避免玩家只剩"出错了"三字干瞪眼。
    final faultReason =
        ref.watch(playerProvider.select((value) => value.faultReason));
    final reason = faultReason.trim();
    // Older engines can return `finished` with a LastError. A reason takes
    // precedence over that legacy status so a crash cannot look like a replay end.
    final failed = faulted || reason.isNotEmpty;
    return Positioned.fill(
      child: Container(
        color: const Color(0x99000000),
        alignment: Alignment.center,
        child: Padding(
          padding: const EdgeInsets.all(24),
          child: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: <Widget>[
                Text(
                  failed ? l10n.playerFaultedTitle : l10n.playerFinished,
                  textAlign: TextAlign.center,
                  style: const TextStyle(
                    color: Color(0xFFFFFFFF),
                    fontSize: 18,
                    fontWeight: FontWeight.w600,
                  ),
                ),
                if (failed) ...<Widget>[
                  const SizedBox(height: 12),
                  Text(
                    reason.isEmpty
                        ? l10n.playerFaultedUnknown
                        : l10n.playerFaultedReasonWithDetail(reason),
                    textAlign: TextAlign.center,
                    style: const TextStyle(
                      color: Color(0xFFD0D0D0),
                      fontSize: 13,
                    ),
                  ),
                  const SizedBox(height: 8),
                  Text(
                    l10n.playerFaultedRetryHint,
                    textAlign: TextAlign.center,
                    style: const TextStyle(
                      color: Color(0xFF9E9E9E),
                      fontSize: 12,
                    ),
                  ),
                ],
                const SizedBox(height: 16),
                FilledButton(
                  onPressed: () {
                    context.pop();
                  },
                  child: Text(l10n.playerExit),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}


/// 引擎自绘 prompt 的透明 IME 层：只负责调出系统键盘和把当前文字同步给
/// 引擎（OpPromptText）。不画输入框/按钮——那些都在引擎帧里，点击也由
/// EngineBridge 的 Pointer 命中引擎自绘热区。
class _EnginePromptKeyboard extends StatefulWidget {
  final PlayerNotifier notifier;
  final int maxLength;
  /// 引擎输入框的当前文本，作为 IME 的初始内容。
  final String initialText;

  const _EnginePromptKeyboard({
    super.key,
    required this.notifier,
    required this.maxLength,
    this.initialText = '',
  });

  @override
  State<_EnginePromptKeyboard> createState() => _EnginePromptKeyboardState();
}

class _EnginePromptKeyboardState extends State<_EnginePromptKeyboard> {
  late final TextEditingController _controller =
      TextEditingController.fromValue(TextEditingValue(
    text: widget.initialText,
    // 预填后光标在末尾：玩家继续输入时是追加语义，而不是覆盖原名。
    selection: TextSelection.collapsed(offset: widget.initialText.length),
  ));
  late final FocusNode _focus = FocusNode(
    onKeyEvent: (node, event) {
      if (!widget.notifier.isRealLive || event is! KeyDownEvent) {
        return KeyEventResult.ignored;
      }
      final logical = event.logicalKey;
      final code = switch (logical) {
        LogicalKeyboardKey.arrowUp => 0x26,
        LogicalKeyboardKey.arrowDown => 0x28,
        LogicalKeyboardKey.tab => 0x09,
        _ => null,
      };
      if (code != null) {
        unawaited(widget.notifier.sendKey(code));
        return KeyEventResult.handled;
      }
      return KeyEventResult.ignored;
    },
  );

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) {
        _focus.requestFocus();
      }
    });
  }

  @override
  void dispose() {
    _focus.dispose();
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    // 只占屏幕顶部一条窄带，避免挡住居中的引擎对话框按钮；opacity 接近 0
    // 让 Flutter 不显示自己的文字/边框，但 TextField 仍然能获得焦点和 IME。
    return Positioned(
      left: 0,
      right: 0,
      top: 0,
      height: 44,
      child: Opacity(
        opacity: 0.01,
        child: TextField(
          controller: _controller,
          focusNode: _focus,
          autofocus: true,
          showCursor: false,
          enableInteractiveSelection: false,
          inputFormatters: widget.maxLength > 0
              ? <TextInputFormatter>[
                  LengthLimitingTextInputFormatter(widget.maxLength),
                ]
              : null,
          style: const TextStyle(color: Colors.transparent),
          decoration: const InputDecoration.collapsed(hintText: ''),
          onChanged: widget.notifier.setPromptText,
          onSubmitted: widget.notifier.isRealLive
              ? (value) => unawaited(widget.notifier.submitName(value))
              : (value) => unawaited(widget.notifier.sendKey(13)),
        ),
      ),
    );
  }
}
