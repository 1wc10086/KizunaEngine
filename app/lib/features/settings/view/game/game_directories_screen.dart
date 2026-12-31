import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kizuna_engine/l10n/app_localizations.dart';
import 'package:path/path.dart' as p;

import '../../../../core/widgets/game_root_dialog.dart';
import '../../../../core/widgets/kizuna_cookie_icon.dart';
import '../../../translation/view/widgets/m3e_widgets.dart';
import '../../viewmodel/settings_notifier.dart';
import '../widgets/kizuna_settings.dart';

class GameDirectoriesScreen extends ConsumerWidget {
  const GameDirectoriesScreen({super.key});

  Future<void> _add(BuildContext context, WidgetRef ref) async {
    final path = await showGameRootDialog(context, initial: '');
    if (path == null || path.trim().isEmpty || !context.mounted) return;
    await ref.read(appSettingsProvider.notifier).addGameRoot(path);
  }

  Future<void> _delete(BuildContext context, WidgetRef ref, String path) async {
    final l = AppLocalizations.of(context);
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (ctx) => M3EDialogScaffold(
        title: l.deleteDirectory,
        content: Text("${l.deleteDirectoryConfirm}\n\n$path"),
        confirmLabel: l.commonConfirm,
        cancelLabel: l.commonCancel,
        danger: true,
        onConfirm: () => Navigator.pop(ctx, true),
      ),
    );
    if (confirmed != true || !context.mounted) return;
    await ref.read(appSettingsProvider.notifier).removeGameRoot(path);
  }

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l = AppLocalizations.of(context);
    final settings = ref.watch(appSettingsProvider);
    final theme = Theme.of(context);
    final colors = theme.colorScheme;
    return Scaffold(
      appBar: AppBar(title: Text(l.gameSettingsRootTitle)),
      body: ListView(
        padding: const EdgeInsets.fromLTRB(16, 12, 16, 24),
        children: [
          Container(
            padding: const EdgeInsets.all(24),
            decoration: BoxDecoration(color: colors.primaryContainer,
              borderRadius: BorderRadius.circular(32)),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
                  Expanded(child: Text(l.gameSettingsRootTitle,
                    style: theme.textTheme.headlineMedium?.copyWith(
                      fontWeight: FontWeight.w700, color: colors.onPrimaryContainer))),
                  const SizedBox(width: 16),
                  Icon(Icons.folder_outlined, size: 32, color: colors.onPrimaryContainer),
                ]),
                const SizedBox(height: 8),
                Text(l.directoryDescription, style: theme.textTheme.bodyMedium?.copyWith(
                  color: colors.onPrimaryContainer)),
                const SizedBox(height: 20),
                FilledButton.icon(
                  style: FilledButton.styleFrom(minimumSize: const Size(120, 48)),
                  onPressed: settings.hasValue ? () => _add(context, ref) : null,
                  icon: const Icon(Icons.add_rounded), label: Text(l.addDirectory)),
              ],
            ),
          ),
          const SizedBox(height: 20),
          for (final path in settings.value?.roots ?? <String>[])
            Padding(
              padding: const EdgeInsets.only(bottom: 12),
              child: KizunaElevatedCard(
                padding: const EdgeInsets.all(16),
                child: Column(crossAxisAlignment: CrossAxisAlignment.end, children: [
                  Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
                    const KizunaCookieIcon(icon: Icons.folder_outlined),
                    const SizedBox(width: 12),
                    Expanded(child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                      Text(p.basename(path), style: theme.textTheme.titleMedium),
                      const SizedBox(height: 4),
                      Text(path, style: theme.textTheme.bodyMedium),
                    ])),
                  ]),
                  M3EOverflowMenu(items: [
                    M3EMenuAction(label: l.deleteDirectory, icon: Icons.delete_outline,
                      danger: true, onPressed: () => _delete(context, ref, path)),
                  ]),
                ]),
              ),
            ),
        ],
      ),
    );
  }
}
