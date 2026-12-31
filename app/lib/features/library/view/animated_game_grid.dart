import 'package:flutter/material.dart';
import 'package:go_router/go_router.dart';

import '../../../core/bridge/engine_bridge.dart';
import '../../../data/services/native_engine_service.dart';
import 'package:kizuna_engine/l10n/app_localizations.dart';
import 'game_card.dart';

/// 游戏库与"创建快捷方式"共用的两列网格排布（所有游戏页保持同一密度）。
///
/// 按屏宽（上限 980dp）算列宽，16:9 封面 + 78dp 信息条；公式与游戏库
/// 原内联写法逐字一致，只是抽出来让两个页面不再各维护一份。
SliverGridDelegateWithFixedCrossAxisCount gameGridDelegateForWidth(
  double screenWidth,
) {
  final double width = screenWidth.clamp(0, 980).toDouble();
  return SliverGridDelegateWithFixedCrossAxisCount(
    crossAxisCount: 2,
    crossAxisSpacing: 12,
    mainAxisSpacing: 12,
    mainAxisExtent: ((width - 36) / 2) * 9 / 16 + 78,
  );
}

/// 网格以游戏目录作为稳定身份。后台扫描更新时只让新增/移除项播放动画，
/// 仍存在的卡片直接更新封面与名称，避免整页重新进入动画。
class AnimatedGameGrid extends StatefulWidget {
  const AnimatedGameGrid({
    super.key,
    required this.entries,
    required this.gridDelegate,
    required this.interactionsEnabled,
    this.onEntryTap,
  });

  final List<ScanEntry> entries;
  final SliverGridDelegate gridDelegate;
  final bool interactionsEnabled;

  /// 点击回调。为空时用默认启动行为（进播放页）；创建快捷方式页给出该
  /// 回调来接管点击（弹创建弹窗），网格本身的动画与身份逻辑保持单点维护。
  final void Function(ScanEntry entry)? onEntryTap;

  @override
  State<AnimatedGameGrid> createState() => _AnimatedGameGridState();
}

class _AnimatedGameGridState extends State<AnimatedGameGrid> {
  final _gridKey = GlobalKey<SliverAnimatedGridState>();
  static const _duration = Duration(milliseconds: 280);
  late List<ScanEntry> _entries = List.of(widget.entries);

  @override
  void didUpdateWidget(covariant AnimatedGameGrid oldWidget) {
    super.didUpdateWidget(oldWidget);
    final grid = _gridKey.currentState;
    if (grid == null) {
      _entries = List.of(widget.entries);
      return;
    }
    final duration = MediaQuery.disableAnimationsOf(context) ? Duration.zero : _duration;
    final next = widget.entries;
    final nextIds = next.map((entry) => entry.directory).toSet();

    // 从后向前删，保证传给 SliverAnimatedGrid 的下标始终对应当前列表。
    for (var index = _entries.length - 1; index >= 0; index--) {
      if (nextIds.contains(_entries[index].directory)) continue;
      final removed = _entries.removeAt(index);
      grid.removeItem(
        index,
        (context, animation) => _card(context, removed, animation, outgoing: true),
        duration: duration,
      );
    }
    final retainedIds = _entries.map((entry) => entry.directory).toSet();
    // 已有项按照新扫描顺序排列；插入新项时使用它在最终列表中的位置。
    _entries = next.where((entry) => retainedIds.contains(entry.directory)).toList();
    for (var index = 0; index < next.length; index++) {
      final item = next[index];
      if (retainedIds.contains(item.directory)) continue;
      _entries.insert(index, item);
      grid.insertItem(index, duration: duration);
    }
  }

  Widget _card(BuildContext context, ScanEntry entry, Animation<double> animation,
      {bool outgoing = false}) {
    final eased = animation.drive(CurveTween(curve: Curves.easeOutCubic));
    return IgnorePointer(
      ignoring: outgoing || !widget.interactionsEnabled,
      child: FadeTransition(
        opacity: eased,
        child: ScaleTransition(
          scale: eased.drive(Tween(begin: .88, end: 1.0)),
          child: GameCard(
            entry: entry,
            onTap: () {
              final onEntryTap = widget.onEntryTap;
              if (onEntryTap != null) {
                onEntryTap(entry);
                return;
              }
              if (entry.brandId.startsWith('krkr') &&
                  !NativeEngineService.engineKrEnabled) {
                ScaffoldMessenger.of(context).showSnackBar(
                  SnackBar(
                    content: Text(AppLocalizations.of(context).libraryKrkrUnavailable),
                  ),
                );
                return;
              }
              context.push(
                '/player/${Uri.encodeComponent(entry.directory)}',
                extra: entry,
              );
            },
          ),
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    return SliverAnimatedGrid(
      key: _gridKey,
      initialItemCount: _entries.length,
      gridDelegate: widget.gridDelegate,
      itemBuilder: (context, index, animation) => _card(context, _entries[index], animation),
    );
  }
}
