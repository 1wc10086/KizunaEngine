import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:kizuna_engine/core/settings/settings_snapshot.dart';
import 'package:kizuna_engine/core/theme/palette.dart';
import 'package:kizuna_engine/core/widgets/kizuna_cookie_icon.dart';
import 'package:kizuna_engine/l10n/app_localizations.dart';

import '../../viewmodel/settings_notifier.dart';
import '../widgets/kizuna_settings.dart';
import '../widgets/settings_scaffold.dart';
import 'theme_mode_menu.dart';

class AppearanceScreen extends ConsumerWidget {
  const AppearanceScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final settings = ref.watch(appSettingsProvider).valueOrDefault;
    return SettingsScaffold(
      title: l10n.appearanceTitle,
      children: <Widget>[
        SettingsCardList(
          title: l10n.settingsSectionAppearance,
          children: <Widget>[
            // 主题模式：点击弹出菜单，锚点在本行下方。
            SettingsCardItem(
              leading: const KizunaCookieIcon(icon: Icons.dark_mode_outlined),
              title: l10n.appearanceThemeMode,
              trailing: Row(
                mainAxisSize: MainAxisSize.min,
                children: <Widget>[
                  Text(themeModeLabel(l10n, settings.themeMode)),
                  const Icon(Icons.chevron_right_rounded),
                ],
              ),
              onPressedAt: (tileContext, _) {
                showThemeModeMenu(
                  tileContext,
                  anchor: menuAnchorBelow(tileContext),
                  current: settings.themeMode,
                  onSelected: (mode) {
                    ref.read(appSettingsProvider.notifier).setThemeMode(mode);
                  },
                );
              },
            ),
            // 配色方案改为独立页面（网格色卡，见 palette_screen.dart）：
            // 色卡带预览，弹窗里放不下这个尺寸。
            SettingsCardItem(
              leading: const KizunaCookieIcon(icon: Icons.color_lens_outlined),
              title: l10n.appearancePalette,
              subtitle: l10n.appearancePaletteNote,
              trailing: Row(
                mainAxisSize: MainAxisSize.min,
                children: <Widget>[
                  _PaletteDot(color: paletteColor(settings.themePaletteId)),
                  const SizedBox(width: 4),
                  const Icon(Icons.chevron_right_rounded),
                ],
              ),
              onPressed: (tileContext) {
                tileContext.push('/appearance/palette');
              },
            ),
            // AMOLED 开关：整行点击等价于切换，Switch 自己也可点。
            SettingsCardItem(
              leading: const KizunaCookieIcon(icon: Icons.contrast),
              title: l10n.appearanceAmoled,
              subtitle: l10n.appearanceAmoledNote,
              trailing: Switch(
                value: settings.amoled,
                onChanged: (value) {
                  ref.read(appSettingsProvider.notifier).setAmoled(value);
                },
              ),
            ),
            // 字号滑块：固定形状，只显示标题与当前百分比，拖动即时预览，
            // 松手提交。
            SettingsSliderItem(
              leading: const KizunaCookieIcon(icon: Icons.format_size),
              title: l10n.appearanceFontScale,
              min: 0.8,
              max: 1.5,
              divisions: 14,
              value: settings.fontScale,
              labelBuilder: (value) => '${(value * 100).round()}%',
              onChangeEnd: (value) {
                ref.read(appSettingsProvider.notifier).setFontScale(value);
              },
            ),
          ],
        ),
      ],
    );
  }
}

class _PaletteDot extends StatelessWidget {
  const _PaletteDot({required this.color});

  final Color color;

  @override
  Widget build(BuildContext context) {
    return Container(
      width: 20,
      height: 20,
      decoration: BoxDecoration(
        color: color,
        shape: BoxShape.circle,
        border: Border.all(color: Theme.of(context).colorScheme.outlineVariant),
      ),
    );
  }
}
