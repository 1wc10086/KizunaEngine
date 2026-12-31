import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:intl/intl.dart';
import 'package:kizuna_engine/l10n/app_localizations.dart';

import '../../../core/settings/usage_stats.dart';
import '../viewmodel/usage_notifier.dart';
import 'widgets/usage_stat_card.dart';

/// 使用统计页：四张全宽波浪卡 + 右下角信息 FAB。
///
/// 卡片版式与信息弹窗对齐 ImageToolbox 的 UsageStatisticsContent：
/// 汇总卡在上、信息靠 FAB 弹窗说明。统计口径只有本应用自己的四项
/// （应用程序打开 / 游戏打开 / 持续活动 / 最后打开的游戏），
/// 数据仅存本地（见 UsageStats）。
class UsageStatisticsScreen extends ConsumerWidget {
  const UsageStatisticsScreen({super.key});

  /// 最后打开的游戏时间：今天显示「今天 HH:mm」，昨天显示「昨天 HH:mm」，
  /// 更早显示本地化日期加时间。
  String _formatLastGameTime(AppLocalizations l10n, DateTime time) {
    final now = DateTime.now();
    final today = DateTime(now.year, now.month, now.day);
    final day = DateTime(time.year, time.month, time.day);
    final timeText = DateFormat.Hm().format(time);
    if (day == today) {
      return '${l10n.usageToday} $timeText';
    }
    if (day == DateTime(now.year, now.month, now.day - 1)) {
      return '${l10n.usageYesterday} $timeText';
    }
    return DateFormat.yMMMd(l10n.localeName).add_Hm().format(time);
  }

  Future<void> _showInfo(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    return showDialog<void>(
      context: context,
      builder: (dialogContext) => AlertDialog(
        title: Text(l10n.usageTitle),
        content: Text(l10n.usageInfoText),
        actions: <Widget>[
          TextButton(
            onPressed: () => Navigator.of(dialogContext).pop(),
            child: Text(l10n.commonClose),
          ),
        ],
      ),
    );
  }

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final UsageStats stats =
        ref.watch(usageStatsProvider).value ?? const UsageStats();
    final DateTime? lastGameAt = stats.lastGameOpenedAt;
    return Scaffold(
      appBar: AppBar(title: Text(l10n.usageTitle)),
      floatingActionButton: FloatingActionButton(
        tooltip: l10n.usageTitle,
        onPressed: () => _showInfo(context),
        child: const Icon(Icons.info_outline),
      ),
      body: ListView(
        padding: const EdgeInsets.fromLTRB(16, 16, 16, 96),
        children: <Widget>[
          UsageStatCard(
            icon: Icons.touch_app,
            value: '${stats.appOpenCount}',
            label: l10n.usageAppOpens,
          ),
          const SizedBox(height: 10),
          UsageStatCard(
            icon: Icons.sports_esports_outlined,
            value: '${stats.gameOpenCount}',
            label: l10n.usageGameOpens,
          ),
          const SizedBox(height: 10),
          UsageStatCard(
            icon: Icons.local_fire_department,
            value: l10n.usageStreakDays(stats.activityStreak(DateTime.now())),
            label: l10n.usageActivityStreak,
          ),
          const SizedBox(height: 10),
          UsageStatCard(
            icon: Icons.date_range,
            value: lastGameAt == null
                ? l10n.usageNotSpecified
                : _formatLastGameTime(l10n, lastGameAt),
            label: l10n.usageLastGame,
          ),
        ],
      ),
    );
  }
}
