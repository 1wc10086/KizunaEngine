import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kizuna_engine/core/settings/settings_models.dart';
import 'package:kizuna_engine/core/settings/settings_snapshot.dart';
import 'package:kizuna_engine/core/widgets/kizuna_cookie_icon.dart';
import 'package:kizuna_engine/l10n/app_localizations.dart';

import '../../viewmodel/settings_notifier.dart';
import '../widgets/kizuna_settings.dart';
import '../widgets/settings_scaffold.dart';

class LanguageScreen extends ConsumerWidget {
  const LanguageScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final settings = ref.watch(appSettingsProvider).valueOrDefault;

    SettingsRadioItem<AppLanguage> radio(
      IconData icon,
      String title,
      AppLanguage value,
    ) {
      return SettingsRadioItem<AppLanguage>(
        leading: KizunaCookieIcon(icon: icon),
        title: title,
        value: value,
        selected: settings.language == value,
        onSelected: (next) {
          ref.read(appSettingsProvider.notifier).setLanguage(next);
        },
      );
    }

    return SettingsScaffold(
      title: l10n.languageSettingsTitle,
      children: <Widget>[
        SettingsCardList(
          title: l10n.languageSettingsTitle,
          children: <Widget>[
            radio(Icons.settings_suggest_outlined, l10n.languageSystem,
                AppLanguage.system),
            radio(Icons.translate, l10n.languageZh, AppLanguage.zh),
            radio(Icons.language, l10n.languageEn, AppLanguage.en),
          ],
        ),
      ],
    );
  }
}
