import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kizuna_engine/core/app_info.dart';
import 'package:kizuna_engine/core/settings/settings_snapshot.dart';
import 'package:kizuna_engine/core/update/update_service.dart';
import 'package:kizuna_engine/core/widgets/kizuna_cookie_icon.dart';
import 'package:kizuna_engine/l10n/app_localizations.dart';

import '../../../core/platform/external_links.dart';
import '../../settings/viewmodel/settings_notifier.dart';
import '../../settings/view/widgets/kizuna_settings.dart';
import '../../update/view/update_dialogs.dart';
import '../../update/viewmodel/update_notifier.dart';

/// “关于”页：版本、仓库/反馈链接、开源许可、自动更新开关。
///
/// 跳浏览器这种副作用直接走 core 的 openExternalUrl —— 它是纯函数式
/// 平台调用，没有需要单测的状态机，不值得再套一层 viewmodel。
class AboutScreen extends ConsumerWidget {
  const AboutScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final settings = ref.watch(appSettingsProvider).valueOrDefault;
    final checking = ref.watch(
      updateCheckProvider.select((state) => state.checking),
    );
    return Scaffold(
      appBar: AppBar(title: Text(l10n.aboutTitle)),
      body: ListView(
        padding: const EdgeInsets.fromLTRB(0, 16, 0, 24),
        children: <Widget>[
          // 头部不是设置行，作为普通块放在第一组上方。
          const _AboutHeader(),
          SettingsCardList(
            maxWidth: 700,
            title: l10n.aboutProject,
            children: <Widget>[
              SettingsCardItem(
                leading: const KizunaCookieIcon(icon: Icons.info_outline),
                title: l10n.aboutVersion,
                trailing: Text('${l10n.appName} $kAppVersion'),
              ),
              SettingsCardItem(
                leading: const KizunaCookieIcon(icon: Icons.send_outlined),
                title: "Telegram",
                trailing: const Icon(Icons.open_in_new_rounded),
                onPressed: (_) => unawaited(openExternalUrl("https://t.me/+APwvr_Uh1F82NmM1")),
              ),
              SettingsCardItem(
                leading: const KizunaCookieIcon(icon: Icons.code),
                title: l10n.aboutRepository,
                trailing: const Icon(Icons.open_in_new_rounded),
                onPressed: (_) =>
                    unawaited(openExternalUrl(UpdateService.repositoryUrl)),
              ),
              SettingsCardItem(
                leading: const KizunaCookieIcon(icon: Icons.bug_report_outlined),
                title: l10n.aboutFeedback,
                trailing: const Icon(Icons.open_in_new_rounded),
                onPressed: (_) =>
                    unawaited(openExternalUrl(UpdateService.issuesUrl)),
              ),
              SettingsCardItem(
                leading:
                    const KizunaCookieIcon(icon: Icons.description_outlined),
                title: l10n.aboutLicenses,
                trailing: const Icon(Icons.chevron_right_rounded),
                onPressed: (tileContext) {
                  showLicensePage(
                    context: tileContext,
                    applicationName: l10n.appName,
                    applicationVersion: kAppVersion,
                  );
                },
              ),
            ],
          ),
          SettingsCardList(
            maxWidth: 700,
            title: l10n.aboutSectionUpdate,
            children: <Widget>[
              SettingsCardItem(
                leading: const KizunaCookieIcon(icon: Icons.update),
                title: l10n.settingsAutoUpdateCheck,
                trailing: Switch(
                  value: settings.autoUpdateCheck,
                  onChanged: (value) {
                    ref
                        .read(appSettingsProvider.notifier)
                        .setAutoUpdateCheck(value);
                  },
                ),
              ),
              SettingsCardItem(
                leading:
                    const KizunaCookieIcon(icon: Icons.system_update_alt),
                title: l10n.aboutCheckUpdate,
                trailing: checking
                    ? const SizedBox(
                        width: 24,
                        height: 24,
                        child: CircularProgressIndicator(strokeWidth: 2),
                      )
                    : const Icon(Icons.system_update),
                onPressed: (tileContext) async {
                  await showUpdateFlow(tileContext, ref);
                },
              ),
            ],
          ),
        ],
      ),
    );
  }
}

class _AboutHeader extends StatelessWidget {
  const _AboutHeader();

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 0, 16, 20),
      child: Center(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: <Widget>[
            Image.asset(
              'assets/images/ic_launcher.png',
              width: 96,
              height: 96,
              semanticLabel: l10n.aboutIconSemantics,
            ),
            const SizedBox(height: 12),
            Text(l10n.appName, style: Theme.of(context).textTheme.headlineSmall),
          ],
        ),
      ),
    );
  }
}
