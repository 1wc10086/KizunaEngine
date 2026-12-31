import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:kizuna_engine/core/widgets/kizuna_cookie_icon.dart';
import 'package:kizuna_engine/l10n/app_localizations.dart';

import '../../../core/bridge/engine_bridge.dart';
import '../../../core/widgets/kizuna_loading.dart';
import '../../library/view/animated_game_grid.dart';
import '../../library/viewmodel/library_notifier.dart';
import '../../tools/view/tool_card.dart';
import 'shortcut_dialog.dart';

/// 创建快捷方式页：顶部说明卡 + 与游戏库相同的游戏网格。
///
/// 点卡片不进游戏，而是弹创建弹窗（见 AnimatedGameGrid.onEntryTap）：
/// 网格的动画/身份逻辑只有一份，这个页面只换点击语义。
class CreateShortcutScreen extends ConsumerWidget {
  const CreateShortcutScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final scheme = Theme.of(context).colorScheme;
    final root = ref.watch(gameRootProvider);
    final games = ref.watch(visibleLibraryProvider);
    final entries = games.value ?? const <ScanEntry>[];

    return Scaffold(
      appBar: AppBar(title: Text(l10n.shortcutTitle)),
      body: LayoutBuilder(
        builder: (context, constraints) {
          // 与游戏库同一规则：大屏限制在 980dp 内居中。
          final horizontal = constraints.maxWidth > 980
              ? (constraints.maxWidth - 980) / 2
              : 0.0;
          final slivers = <Widget>[
            SliverToBoxAdapter(
              child: Padding(
                padding: const EdgeInsets.fromLTRB(16, 16, 16, 0),
                child: ToolCard(
                  icon: Icons.add_box_outlined,
                  title: l10n.shortcutSelectGame,
                  description: l10n.shortcutSelectGameDesc,
                  color: scheme.primaryContainer,
                ),
              ),
            ),
            if (games.isLoading && !games.hasValue)
              SliverFillRemaining(
                hasScrollBody: false,
                child: Center(
                  child: KizunaLoadingIndicator(
                    semanticsLabel: l10n.commonLoading,
                  ),
                ),
              )
            else if (entries.isEmpty)
              SliverFillRemaining(
                hasScrollBody: false,
                child: Center(
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    children: <Widget>[
                      const KizunaCookieIcon(
                        icon: Icons.sports_esports_outlined,
                        size: 64,
                        iconSize: 32,
                      ),
                      const SizedBox(height: 16),
                      Text(l10n.libraryNoGames),
                      if (root.isEmpty) ...<Widget>[
                        const SizedBox(height: 12),
                        FilledButton(
                          onPressed: () => context.push('/game-directories'),
                          child: Text(l10n.settingsGameRoot),
                        ),
                      ],
                    ],
                  ),
                ),
              )
            else
              SliverPadding(
                padding: const EdgeInsets.fromLTRB(12, 12, 12, 0),
                sliver: AnimatedGameGrid(
                  entries: entries,
                  interactionsEnabled: true,
                  gridDelegate: gameGridDelegateForWidth(
                    MediaQuery.sizeOf(context).width,
                  ),
                  onEntryTap: (entry) =>
                      showCreateShortcutDialog(context, entry),
                ),
              ),
            const SliverToBoxAdapter(child: SizedBox(height: 24)),
          ];
          return Padding(
            padding: EdgeInsets.symmetric(horizontal: horizontal),
            child: CustomScrollView(slivers: slivers),
          );
        },
      ),
    );
  }
}
