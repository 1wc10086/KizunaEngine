import 'package:flutter/material.dart';
import 'package:go_router/go_router.dart';
import 'package:kizuna_engine/core/widgets/kizuna_cookie_icon.dart';
import 'package:kizuna_engine/l10n/app_localizations.dart';

import 'widgets/kizuna_settings.dart';
import 'widgets/settings_scaffold.dart';

/// 设置首页：只是一个分组入口表，全部状态都在各子页面里。
class SettingsScreen extends StatelessWidget {
  const SettingsScreen({super.key});

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    return SettingsScaffold(
      title: l10n.settingsTitle,
      children: <Widget>[
        SettingsCardList(
          title: l10n.settingsSectionAppearance,
          children: <Widget>[
            SettingsCardItem(
              leading: const KizunaCookieIcon(icon: Icons.palette_outlined),
              title: l10n.settingsAppearanceEntry,
              trailing: const Icon(Icons.chevron_right_rounded),
              onPressed: (context) => context.push('/appearance'),
            ),
          ],
        ),
        SettingsCardList(
          title: l10n.settingsSectionGame,
          children: <Widget>[
            SettingsCardItem(
              leading:
                  const KizunaCookieIcon(icon: Icons.sports_esports_outlined),
              title: l10n.settingsGameEntry,
              trailing: const Icon(Icons.chevron_right_rounded),
              onPressed: (context) => context.push('/game-settings'),
            ),
            SettingsCardItem(
              leading: const KizunaCookieIcon(icon: Icons.speed_outlined),
              title: l10n.frameRateSettingsEntry,
              trailing: const Icon(Icons.chevron_right_rounded),
              onPressed: (context) => context.push('/frame-rate'),
            ),
          ],
        ),
        SettingsCardList(
          title: l10n.settingsSectionLanguage,
          children: <Widget>[
            SettingsCardItem(
              leading: const KizunaCookieIcon(icon: Icons.translate),
              title: l10n.settingsLanguageEntry,
              trailing: const Icon(Icons.chevron_right_rounded),
              onPressed: (context) => context.push('/language'),
            ),
          ],
        ),
        SettingsCardList(
          title: l10n.settingsSectionMore,
          children: <Widget>[
            SettingsCardItem(
              leading: const KizunaCookieIcon(icon: Icons.info_outline),
              title: l10n.settingsAboutEntry,
              trailing: const Icon(Icons.chevron_right_rounded),
              onPressed: (context) => context.push('/about'),
            ),
          ],
        ),
      ],
    );
  }
}
