import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:kizuna_engine/l10n/app_localizations.dart';

import '../../../core/bridge/engine_bridge.dart';
import '../../../data/services/native_engine_service.dart';
import '../viewmodel/library_notifier.dart';

/// 游戏名只显示前五个字——用 runes 而不是 substring(0, 5)：
/// substring 按 UTF-16 码元切，遇到 emoji/扩展区汉字会切出半个代理对。
String firstFiveRunes(String text) => String.fromCharCodes(text.runes.take(5));

/// 搜索条下方的最近游玩行：固定的使用统计按钮 + 横滑的最近游戏按钮。
///
/// 布局约定（与 library_screen 的固定高度头 sliver 对齐）：
/// 最左边统计按钮不随横滑移动（在滚动区之外），右边按钮区可横向滑动；
/// 按钮最多 5 个（由 recentGameEntriesProvider 截取）。整行高度刻意压低，
/// 多个按钮并排也只占一条窄行。
class RecentGamesStrip extends ConsumerWidget {
  const RecentGamesStrip({super.key});

  /// 与游戏库网格完全相同的启动路径（含 krkr 未内置时的提示），
  /// 避免从最近区直接进到报错页才发现这部作品不能播。
  void _launchGame(BuildContext context, ScanEntry entry) {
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
  }

  Widget _gameIcon(BuildContext context, ScanEntry entry) {
    final scheme = Theme.of(context).colorScheme;
    final fallback = Icon(
      Icons.sports_esports_outlined,
      size: 20,
      color: scheme.onPrimaryContainer,
    );
    if (entry.coverPath.isEmpty) {
      return fallback;
    }
    return ClipRRect(
      borderRadius: BorderRadius.circular(6),
      child: Image.file(
        File(entry.coverPath),
        width: 26,
        height: 26,
        fit: BoxFit.cover,
        // 按钮里只显示 26dp：原图整图解码纯属浪费（理由同 GameCard）。
        cacheWidth: 78,
        errorBuilder: (context, error, stackTrace) => fallback,
      ),
    );
  }

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final scheme = Theme.of(context).colorScheme;
    final entries = ref.watch(recentGameEntriesProvider);
    return Card(
      margin: const EdgeInsets.fromLTRB(16, 6, 16, 6),
      child: Padding(
        padding: const EdgeInsets.all(6),
        child: Row(
          children: <Widget>[
            // 固定区：统计入口永远在最左边，横滑时它不动。
            IconButton.filled(
              tooltip: l10n.usageTitle,
              style: IconButton.styleFrom(
                backgroundColor: scheme.tertiaryContainer,
                foregroundColor: scheme.onTertiaryContainer,
              ),
              icon: const Icon(Icons.bar_chart_rounded),
              onPressed: () => context.push('/usage-statistics'),
            ),
            const SizedBox(width: 8),
            Expanded(
              child: entries.isEmpty
                  ? Align(
                      alignment: Alignment.centerLeft,
                      child: Text(
                        l10n.usageNoRecentGames,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: Theme.of(context).textTheme.bodySmall?.copyWith(
                              color: scheme.onSurfaceVariant,
                            ),
                      ),
                    )
                  : SingleChildScrollView(
                      scrollDirection: Axis.horizontal,
                      child: Row(
                        children: <Widget>[
                          for (var i = 0; i < entries.length; i++) ...[
                            if (i > 0) const SizedBox(width: 8),
                            FilledButton.icon(
                              onPressed: () =>
                                  _launchGame(context, entries[i]),
                              style: FilledButton.styleFrom(
                                backgroundColor: scheme.primaryContainer,
                                foregroundColor: scheme.onPrimaryContainer,
                                minimumSize: const Size(0, 40),
                                padding: const EdgeInsets.symmetric(
                                  horizontal: 12,
                                ),
                                shape: const StadiumBorder(),
                              ),
                              icon: _gameIcon(context, entries[i]),
                              label: Text(firstFiveRunes(entries[i].name)),
                            ),
                          ],
                        ],
                      ),
                    ),
            ),
          ],
        ),
      ),
    );
  }
}
