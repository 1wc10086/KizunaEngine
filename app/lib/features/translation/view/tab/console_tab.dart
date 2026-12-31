import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kizuna_engine/l10n/app_localizations.dart';
import 'package:m3e_core/m3e_core.dart';
import 'package:path/path.dart' as p;

import '../../model/translation_state.dart';
import '../../viewmodel/translation_notifier.dart';
import '../translation_labels.dart';
import '../translation_screen.dart';
import '../widgets/kizuna_card.dart';
import '../widgets/m3e_widgets.dart';

/// 控制台展示进度、用量和日志；开始和停止命令由 ViewModel 执行。
class ConsoleTab extends ConsumerStatefulWidget {
  const ConsoleTab({super.key});

  @override
  ConsumerState<ConsoleTab> createState() => _ConsoleTabState();
}

class _ConsoleTabState extends ConsumerState<ConsoleTab> {
  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    final state = ref.watch(translationProvider);
    final notifier = ref.read(translationProvider.notifier);
    final theme = Theme.of(context);

    return Scaffold(
      // 透明 Scaffold 只是为了挂 FAB：body 由外层 TranslationScreen 的
      // TabBarView 提供，这里叠一个浮动按钮。
      backgroundColor: Colors.transparent,
      floatingActionButton: _StartStopFab(
        running: state.isRunning,
        onStart: () => unawaited(notifier.start()),
        onStop: () => unawaited(_confirmStop(context, notifier, l10n)),
      ),
      body: ListView(
        key: const PageStorageKey('translation-console'),
        padding: const EdgeInsets.fromLTRB(16, 16, 16, 96),
        children: <Widget>[
          // ── 进度卡（跨两列，对应 FlClash 的"流量/内存"大卡）──
          KizunaStatCard(
            icon: Icons.donut_large_outlined,
            label: l10n.translationProgress,
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              mainAxisSize: MainAxisSize.min,
              children: <Widget>[
                M3EScope(
                  child: M3ELinearProgressIndicator(
                    value: state.progress,
                  ),
                ),
                const SizedBox(height: 10),
                Row(
                  children: <Widget>[
                    Expanded(
                      child: Text(
                        translationProgressText(l10n, state),
                        style: theme.textTheme.bodyMedium,
                      ),
                    ),
                    Text(
                      switch (state.jobState) {
                        TranslationJobState.running => l10n.translationConsoleRunning,
                        TranslationJobState.done => l10n.translationFinishedOk,
                        TranslationJobState.failed => l10n.translationFinishedFailed,
                        TranslationJobState.canceled => l10n.translationCanceledState,
                        TranslationJobState.idle => l10n.translationConsoleIdle,
                      },
                      style: theme.textTheme.labelMedium?.copyWith(
                        color: state.isRunning
                            ? theme.colorScheme.primary
                            : theme.colorScheme.onSurfaceVariant,
                      ),
                    ),
                  ],
                ),
              ],
            ),
          ),
          const SizedBox(height: kCardGap),

          // ── 两张并排的"上下文"卡：当前文件 / 当前预设 ──
          IntrinsicHeight(
            child: Row(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: <Widget>[
                Expanded(
                  child: KizunaStatCard(
                    icon: Icons.description_outlined,
                    label: l10n.translationCurrentFile,
                    child: _ValueText(
                      value: state.file == null
                          ? l10n.translationNoConfigFile
                          : p.basename(state.file!.inputPath),
                    ),
                  ),
                ),
                const SizedBox(width: kCardGap),
                Expanded(
                  child: KizunaStatCard(
                    icon: Icons.smart_toy_outlined,
                    label: l10n.translationCurrentPreset,
                    child: _ValueText(
                      value: state.preset == null
                          ? l10n.translationNoConfigPreset
                          : state.preset!.name,
                    ),
                  ),
                ),
              ],
            ),
          ),
          const SizedBox(height: kCardGap),

          // ── 用量卡：token / 请求 / 失败 / 耗时 / 速度 ──
          KizunaStatCard(
            icon: Icons.token_outlined,
            label: l10n.translationTokenUsage,
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: <Widget>[
                _StatRow(
                  icon: Icons.input,
                  label: l10n.translationPromptTokens,
                  value: '${state.promptTokens}',
                ),
                _StatRow(
                  icon: Icons.output,
                  label: l10n.translationCompletionTokens,
                  value: '${state.completionTokens}',
                ),
                _StatRow(
                  icon: Icons.swap_horiz,
                  label: l10n.translationRequests,
                  value: '${state.requests}',
                ),
                _StatRow(
                  icon: Icons.error_outline,
                  label: l10n.translationFailedRequests,
                  value: '${state.failed}',
                  danger: state.failed > 0,
                ),
                _StatRow(
                  icon: Icons.timer_outlined,
                  label: l10n.translationElapsed,
                  value: _formatElapsed(state.elapsedMs),
                ),
                _StatRow(
                  icon: Icons.speed_outlined,
                  label: l10n.translationThroughput,
                  value: '${state.unitsPerSecond.toStringAsFixed(1)}/s',
                ),
              ],
            ),
          ),
          const SizedBox(height: kCardGap),

          // ── 日志卡：占满剩余高度 ──
          KizunaStatCard(
            icon: Icons.terminal,
            label: l10n.translationTabConsole,
            child: SizedBox(
              height: 220,
              child: state.logs.isEmpty
                  ? Center(
                      child: Text(
                        l10n.commonEmpty,
                        style: theme.textTheme.bodySmall?.copyWith(
                          color: theme.colorScheme.onSurfaceVariant,
                        ),
                      ),
                    )
                  : ListView.builder(
                      padding: EdgeInsets.zero,
                      itemCount: state.logs.length,
                      itemBuilder: (context, index) {
                        final log = state.logs[index];
                        return Padding(
                          padding: const EdgeInsets.symmetric(vertical: 1),
                          child: Text(
                            '${log.time} ${translationLogText(l10n, log)}',
                            style: theme.textTheme.bodySmall?.copyWith(
                              color: log.level == 'error'
                                  ? theme.colorScheme.error
                                  : log.level == 'warn'
                                      ? theme.colorScheme.tertiary
                                      : null,
                              fontFeatures: const <FontFeature>[
                                FontFeature.tabularFigures(),
                              ],
                            ),
                          ),
                        );
                      },
                    ),
            ),
          ),
        ],
      ),
    );
  }

  /// 关闭翻译前先确认（需求：关闭时弹窗提示是否要关闭）。
  Future<void> _confirmStop(
    BuildContext context,
    TranslationNotifier notifier,
    AppLocalizations l10n,
  ) async {
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (dialogContext) => M3EDialogScaffold(
        title: l10n.translationToggleStop,
        content: Text(l10n.translationStopConfirm),
        confirmLabel: l10n.commonConfirm,
        cancelLabel: l10n.commonCancel,
        danger: true,
        onConfirm: () => Navigator.of(dialogContext).pop(true),
        onCancel: () => Navigator.of(dialogContext).pop(false),
      ),
    );
    if (confirmed == true && context.mounted) {
      await notifier.cancel();
    }
  }

  static String _formatElapsed(int ms) {
    if (ms <= 0) {
      return '0s';
    }
    final seconds = ms / 1000;
    if (seconds < 60) {
      return '${seconds.toStringAsFixed(1)}s';
    }
    final minutes = seconds / 60;
    return '${minutes.toStringAsFixed(1)}m';
  }
}

/// 控制台用同一个 Hero 标识，切换开始/停止只改变颜色、图标和操作。
class _StartStopFab extends StatelessWidget {
  const _StartStopFab({
    required this.running,
    required this.onStart,
    required this.onStop,
  });

  final bool running;
  final VoidCallback onStart;
  final VoidCallback onStop;

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    final l10n = AppLocalizations.of(context);
    return FloatingActionButton(
      heroTag: 'translation-start-stop',
      backgroundColor: running ? colors.errorContainer : colors.secondaryContainer,
      foregroundColor: running ? colors.onErrorContainer : colors.onSecondaryContainer,
      tooltip: running ? l10n.translationToggleStop : l10n.translationToggleStart,
      onPressed: running ? onStop : onStart,
      child: Icon(running ? Icons.stop_rounded : Icons.play_arrow_rounded),
    );
  }
}

/// 卡片里的大号值文本（当前文件/预设名）。
class _ValueText extends StatelessWidget {
  const _ValueText({required this.value});

  final String value;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Text(
      value,
      style: theme.textTheme.titleMedium,
      maxLines: 1,
      overflow: TextOverflow.ellipsis,
    );
  }
}

/// 统计行：左 icon + 标签，右侧值。
class _StatRow extends StatelessWidget {
  const _StatRow({
    required this.icon,
    required this.label,
    required this.value,
    this.danger = false,
  });

  final IconData icon;
  final String label;
  final String value;
  final bool danger;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final muted = theme.colorScheme.onSurfaceVariant;
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 3),
      child: Row(
        children: <Widget>[
          Icon(icon, size: 16, color: danger ? theme.colorScheme.error : muted),
          const SizedBox(width: 8),
          Expanded(
            child: Text(
              label,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: theme.textTheme.bodySmall?.copyWith(color: muted),
            ),
          ),
          Text(
            value,
            style: theme.textTheme.bodySmall?.copyWith(
              color: danger ? theme.colorScheme.error : null,
              fontFeatures: const <FontFeature>[FontFeature.tabularFigures()],
            ),
          ),
        ],
      ),
    );
  }
}
