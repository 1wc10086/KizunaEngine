import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kizuna_engine/core/settings/settings_models.dart';
import 'package:kizuna_engine/core/settings/settings_snapshot.dart';
import 'package:kizuna_engine/core/widgets/kizuna_cookie_icon.dart';
import 'package:kizuna_engine/l10n/app_localizations.dart';

import '../../viewmodel/settings_notifier.dart';
import '../widgets/kizuna_settings.dart';
import '../widgets/settings_scaffold.dart';

/// 帧率上限设置。
///
/// 只影响宿主的合成/渲染节拍，不改引擎内部的逻辑帧（WAIT FRAME 仍按
/// 引擎自己的帧计数推进）。因此这里的"自动"= 不限流，与播放页既有的
/// 33ms 合成上限是同一层语义。
class FrameRateScreen extends ConsumerWidget {
  const FrameRateScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final settings = ref.watch(appSettingsProvider).valueOrDefault;

    SettingsRadioItem<AppFrameRate> radio(
      IconData icon,
      String title,
      String subtitle,
      AppFrameRate value,
    ) {
      return SettingsRadioItem<AppFrameRate>(
        leading: KizunaCookieIcon(icon: icon),
        title: title,
        subtitle: subtitle,
        value: value,
        selected: settings.frameRate == value,
        onSelected: (next) {
          ref.read(appSettingsProvider.notifier).setFrameRate(next);
        },
      );
    }

    return SettingsScaffold(
      title: l10n.frameRateSettingsTitle,
      children: <Widget>[
        SettingsCardList(
          title: l10n.settingsSectionGame,
          children: <Widget>[
            radio(
              Icons.auto_awesome_outlined,
              l10n.frameRateAuto,
              l10n.frameRateAutoNote,
              AppFrameRate.auto,
            ),
            radio(
              Icons.speed_outlined,
              l10n.frameRate120,
              l10n.frameRate120Note,
              AppFrameRate.h120,
            ),
            radio(
              Icons.speed_outlined,
              l10n.frameRate90,
              l10n.frameRate90Note,
              AppFrameRate.h90,
            ),
            radio(
              Icons.speed_outlined,
              l10n.frameRate60,
              l10n.frameRate60Note,
              AppFrameRate.h60,
            ),
            radio(
              Icons.speed_outlined,
              l10n.frameRate30,
              l10n.frameRate30Note,
              AppFrameRate.h30,
            ),
          ],
        ),
      ],
    );
  }
}
