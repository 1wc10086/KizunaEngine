import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kizuna_engine/l10n/app_localizations.dart';

import '../../core/bridge/engine_bridge.dart';
import 'player_notifier.dart';
import 'siglus_menu_labels.dart';

/// 主界面菜单项的 key。
///
/// Bishop 的 key 来自 bsxx.cfg `[title phase]`（op/start/load/museum/config/quit）；
/// 其它品牌（Over-Dose、BLACKPACKAGE、TMR-Hiro）用的是自己的标签名
/// （START/LOAD/OMAKE/END、CONTINUE/…）。这里把两套写法集中在一处，
/// 免得每个调用点多写一串字面量判断。
class TitleKeys {
  static const String opening = 'op';
  static const String start = 'start';
  static const String load = 'load';
  static const String museum = 'museum';
  static const String config = 'config';
  static const String quit = 'quit';

  /// TMR-Hiro 标题脚本里的“退出”标签（`start` 的 op1/0x23 记录）。
  static const String tmrEnd = 'END';

  /// 退出类（需要先弹宿主确认框）。
  ///
  /// 只有 Bishop 的 quit 需要宿主弹框：TMR-Hiro 的「終了」由引擎自己弹
  /// 游戏内确认框（原版就是这样），宿主再弹一个会叠成两层。
  static const Set<String> quits = <String>{quit};
}


// Discrete native buttons can be selected by their engine-provided key.
// Sliders retain coordinate input so dragging still changes the value.
bool kaguyaTitleAction(TitleMenuItem item) =>
    item.enabled &&
    !item.key.startsWith('volume:') &&
    item.key != 'opacity-level';

class KaguyaTitleButton extends StatelessWidget {
  final VoidCallback onPress;
  final VoidCallback onSelect;
  final VoidCallback onCancel;

  const KaguyaTitleButton({
    super.key,
    required this.onPress,
    required this.onSelect,
    required this.onCancel,
  });

  @override
  Widget build(BuildContext context) {
    return GestureDetector(
      behavior: HitTestBehavior.opaque,
      onTapDown: (_) => onPress(),
      onTap: onSelect,
      onTapCancel: onCancel,
      child: const SizedBox.expand(),
    );
  }
}

/// 主界面（标题菜单）的交互层。
///
/// 画面本身由引擎合成（title_base + 菜单图），这里只做两件引擎不该做的事：
///  1. 把游戏坐标系的按钮矩形换算成当前布局下的点击区域；
///  2. 把"玩家选了哪一项"回传给引擎。
///
/// 读档、鉴赏、环境设定都不再开 Flutter 路由：前两者由引擎用游戏自己的
/// [data screen] / [museum phase] 画面绘制，环境设定则由引擎发宿主动作，
/// 播放页收到后打开 Flutter 设置。这样存档/鉴赏的视觉与命中始终和原版一致。
class TitleLayer extends ConsumerWidget {
  final PlayerNotifier notifier;
  final VoidCallback onExit;

  /// Native menu renderers own presentation. Kaguya additionally exposes
  /// discrete button keys, so its transparent regions forward those keys
  /// while the stage retains coordinate-only interactions.
  final bool engineDrawn;

  const TitleLayer({
    super.key,
    required this.notifier,
    required this.onExit,
    this.engineDrawn = false,
  });

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final menu = ref.watch(playerProvider.select((value) => value.titleMenu));
    final width = ref.watch(playerProvider.select((value) => value.width));
    final height = ref.watch(playerProvider.select((value) => value.height));
    // Kaguya hit-tests on the stage, using the same fitted rectangle as
    // the frame. A second gesture layer can intercept taps in letterboxing.
    if (notifier.isKaguya ||
        (engineDrawn && !notifier.isSiglus) ||
        menu.isEmpty ||
        width <= 0 ||
        height <= 0) {
      return const SizedBox.shrink();
    }
    return Positioned.fill(
      child: LayoutBuilder(
        builder: (context, constraints) {
          // 引擎坐标系 -> 逻辑像素：与画面用同一套等比缩放 + 垂直居中，
          // 保证热区和画面上看到的按钮严丝合缝。
          final scale = constraints.maxWidth / width;
          final offsetY = (constraints.maxHeight - height * scale) / 2;
          return MouseRegion(
            // 标题按钮图有 2 帧（常态/悬停），高亮由引擎按 HoveredButton 选帧。
            // 舞台层的 moveTo 在标题菜单存在时会被 overlayActive 拦掉，所以这里
            // 直接按画面坐标转发 hover，否则鼠标端永远看不到悬停帧。
            onHover: notifier.isKaguya ? null : (event) {
              final x = (event.localPosition.dx / scale).floor();
              final y = ((event.localPosition.dy - offsetY) / scale).floor();
              if (x < 0 || y < 0 || x >= width || y >= height) {
                return;
              }
              notifier.hover(x, y);
            },
            child: Stack(
              children: <Widget>[
                for (final item in menu)
                  if (item.enabled &&
                      (!notifier.isKaguya || kaguyaTitleAction(item)))
                    Positioned(
                      left: item.x * scale,
                      top: offsetY + item.y * scale,
                      width: item.width * scale,
                      height: item.height * scale,
                      // Kaguya owns its button art. The transparent tap region
                      // forwards the key and preserves the native press sprite.
                      // Other semantic menus retain their existing Listener.
                      child: notifier.isKaguya
                          ? KaguyaTitleButton(
                              onPress: () => notifier.press(
                                item.x + item.width ~/ 2,
                                item.y + item.height ~/ 2,
                              ),
                              onSelect: () => notifier.selectTitleItem(item.key),
                              onCancel: notifier.cancelPointerPress,
                            )
                          : Listener(
                        behavior: HitTestBehavior.opaque,
                        onPointerUp: (_) => _select(context, item),
                        child: MouseRegion(
                          cursor: SystemMouseCursors.click,
                          child: notifier.isSiglus
                              ? Material(
                                  color: Theme.of(context).colorScheme.surface,
                                  shape: const StadiumBorder(),
                                  child: Center(
                                    child: FittedBox(
                                      fit: BoxFit.scaleDown,
                                      child: Text(siglusSystemMenuButton(
                                        AppLocalizations.of(context),
                                        item.key,
                                        item.label,
                                      )),
                                    ),
                                  ),
                                )
                              : const SizedBox.expand(),
                        ),
                      ),
                    ),
              ],
            ),
          );
        },
      ),
    );
  }

  Future<void> _select(BuildContext context, TitleMenuItem item) async {
    // 退出要先确认：两款引擎的“退出”标签不同（quit / END），
    // 统一由 TitleKeys.quits 判定。
    if (!notifier.isSiglus && TitleKeys.quits.contains(item.key)) {
      await _confirmQuit(context);
      return;
    }
    // 其余都交回引擎：start/op 进剧情，load/OMAKE/museum 由引擎发宿主动作，
    // 宿主不再自己实现这些界面（存档列表除外，它走 hostRequest=load）。
    await notifier.selectTitleItem(item.key);
  }

  Future<void> _confirmQuit(BuildContext context) async {
    final l10n = AppLocalizations.of(context);
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (dialogContext) => AlertDialog(
        title: Text(l10n.playerQuitTitle),
        content: Text(l10n.playerQuitMessage),
        actions: <Widget>[
          TextButton(
            onPressed: () => Navigator.of(dialogContext).pop(false),
            child: Text(l10n.commonCancel),
          ),
          FilledButton(
            onPressed: () => Navigator.of(dialogContext).pop(true),
            child: Text(l10n.commonConfirm),
          ),
        ],
      ),
    );
    if (confirmed == true && context.mounted) {
      onExit();
    }
  }
}
