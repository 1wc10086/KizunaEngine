import 'package:kizuna_engine/l10n/app_localizations.dart';

/// 翻译页的三个 tab（控制台 / 配置 / 预设）。
enum TranslationTab { console, config, presets }

extension TranslationTabX on TranslationTab {
  String label(AppLocalizations l10n) => switch (this) {
        TranslationTab.console => l10n.translationTabConsole,
        TranslationTab.config => l10n.translationTabConfig,
        TranslationTab.presets => l10n.translationTabPresets,
      };
}
