import 'package:go_router/go_router.dart';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kizuna_engine/core/settings/settings_snapshot.dart';
import 'package:kizuna_engine/core/widgets/kizuna_cookie_icon.dart';
import 'package:kizuna_engine/l10n/app_localizations.dart';

import '../../viewmodel/settings_notifier.dart';
import '../widgets/kizuna_settings.dart';
import '../widgets/settings_scaffold.dart';

/// 游戏相关设置：根目录 + 消息框开关。
class GameSettingsScreen extends ConsumerWidget {
  const GameSettingsScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final settings = ref.watch(appSettingsProvider).valueOrDefault;

    return SettingsScaffold(
      title: l10n.gameSettingsTitle,
      children: <Widget>[
        SettingsCardList(
          title: l10n.settingsSectionGame,
          children: <Widget>[
            SettingsCardItem(
              leading: const KizunaCookieIcon(icon: Icons.folder_outlined),
              title: l10n.gameSettingsRootTitle,
              subtitle: settings.roots.join("\n"),
              trailing: const Icon(Icons.chevron_right_rounded),
              onPressed: (_) => context.push('/game-directories'),
            ),
            SettingsCardItem(
              leading:
                  const KizunaCookieIcon(icon: Icons.chat_bubble_outline),
              title: l10n.gameSettingsShowMessageFrame,
              trailing: Switch(
                value: settings.showMessageFrame,
                onChanged: (value) {
                  ref
                      .read(appSettingsProvider.notifier)
                      .setShowMessageFrame(value);
                },
              ),
            ),
          ],
        ),
      ],
    );
  }
}
