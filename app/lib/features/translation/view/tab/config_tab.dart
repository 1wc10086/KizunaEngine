import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kizuna_engine/l10n/app_localizations.dart';
import 'package:m3e_core/m3e_core.dart';
import 'package:path/path.dart' as p;

import '../../../../core/settings/settings.dart';
import '../../model/translation_format.dart';
import '../../viewmodel/translation_notifier.dart';
import '../translation_screen.dart';
import '../widgets/kizuna_card.dart';
import '../widgets/m3e_widgets.dart';

class ConfigTab extends ConsumerWidget {
  const ConfigTab({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = AppLocalizations.of(context);
    final state = ref.watch(translationProvider);
    final notifier = ref.read(translationProvider.notifier);
    final colors = Theme.of(context).colorScheme;

    return Scaffold(
      backgroundColor: Colors.transparent,
      floatingActionButton: FloatingActionButton(
        heroTag: 'translation-add-script',
        tooltip: l10n.translationAddScript,
        backgroundColor: colors.secondaryContainer,
        foregroundColor: colors.onSecondaryContainer,
        onPressed: state.isRunning ? null : () => unawaited(_addFile(context, notifier)),
        child: const Icon(Icons.add),
      ),
      body: ListView(
        key: const PageStorageKey('translation-scripts'),
        padding: const EdgeInsets.fromLTRB(16, 16, 16, 96),
        children: <Widget>[
          if (state.files.isEmpty)
            TranslationEmptyHint(
              icon: Icons.description_outlined,
              text: l10n.translationNoConfigFile,
            ),
          for (var i = 0; i < state.files.length; i++) ...<Widget>[
            _FileCard(
              key: ValueKey(state.files[i].inputPath),
              file: state.files[i],
              selected: i == state.selectedFile,
              running: state.isRunning,
              onSelect: () => notifier.selectFile(i),
              notifier: notifier,
            ),
            const SizedBox(height: kCardGap),
          ],
        ],
      ),
    );
  }

  Future<void> _addFile(BuildContext context, TranslationNotifier notifier) async {
    final value = await showDialog<String>(context: context, builder: (_) => const _AddFileDialog());
    if (value == null || value.trim().isEmpty || !context.mounted) return;
    await notifier.addFile(value);
  }
}

class _AddFileDialog extends StatefulWidget {
  const _AddFileDialog();

  @override
  State<_AddFileDialog> createState() => _AddFileDialogState();
}

class _AddFileDialogState extends State<_AddFileDialog> {
  final _path = TextEditingController();

  @override
  void dispose() {
    _path.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    return M3EDialogScaffold(
      title: l10n.translationAddScript,
      confirmLabel: l10n.commonConfirm,
      cancelLabel: l10n.commonCancel,
      onConfirm: () => Navigator.of(context).pop(_path.text),
      onCancel: () => Navigator.of(context).pop(),
      content: TextField(
        controller: _path,
        autofocus: true,
        autocorrect: false,
        decoration: InputDecoration(labelText: l10n.translationFilePath),
        onSubmitted: (value) => Navigator.of(context).pop(value),
      ),
    );
  }
}

class _FileCard extends StatelessWidget {
  const _FileCard({
    super.key,
    required this.file,
    required this.selected,
    required this.running,
    required this.onSelect,
    required this.notifier,
  });

  final TranslatorStoredFile file;
  final bool selected;
  final bool running;
  final VoidCallback onSelect;
  final TranslationNotifier notifier;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    return KizunaCard(
      isSelected: selected,
      onPressed: running ? null : onSelect,
      child: KizunaCardBody(
        title: p.basename(file.inputPath),
        lines: <KizunaCardLine>[
          KizunaCardLine(
            icon: Icons.insert_drive_file_outlined,
            label: l10n.translationScriptCardFile,
            value: p.dirname(file.inputPath),
          ),
          KizunaCardLine(
            icon: Icons.settings_suggest_outlined,
            label: l10n.translationScriptCardFormat,
            value: file.formatName.isEmpty ? '—' : file.formatName,
          ),
          KizunaCardLine(
            icon: Icons.speed_outlined,
            label: l10n.translationSpeed,
            value: switch (file.speed) {
              TranslatorSpeed.normal => l10n.translationSpeedNormal,
              TranslatorSpeed.fast => l10n.translationSpeedFast,
              TranslatorSpeed.turbo => l10n.translationSpeedTurbo,
            },
          ),
        ],
        trailing: M3EOverflowMenu(
          enabled: !running,
          items: <M3EMenuAction>[
            M3EMenuAction(
              label: l10n.translationEditScript,
              icon: Icons.edit_outlined,
              onPressed: () => unawaited(_editFile(context)),
            ),
            M3EMenuAction(
              label: l10n.translationRemoveFile,
              icon: Icons.delete_outline,
              danger: true,
              onPressed: () => unawaited(_confirmDeleteFile(context, l10n)),
            ),
          ],
        ),
      ),
    );
  }

  Future<void> _editFile(BuildContext context) async {
    final result = await showDialog<_FileEditResult>(
      context: context,
      builder: (_) => _FileEditDialog(file: file, detectFormats: notifier.detectFormats),
    );
    if (result == null || !context.mounted) return;
    await notifier.updateFile(file.inputPath, outputPath: result.outputPath, format: result.format, speed: result.speed);
  }

  Future<void> _confirmDeleteFile(BuildContext context, AppLocalizations l10n) async {
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (dialogContext) => M3EDialogScaffold(
        title: l10n.translationDeleteScriptTitle,
        content: Text(l10n.translationDeleteScriptBody),
        confirmLabel: l10n.commonConfirm,
        cancelLabel: l10n.commonCancel,
        danger: true,
        onConfirm: () => Navigator.of(dialogContext).pop(true),
        onCancel: () => Navigator.of(dialogContext).pop(false),
      ),
    );
    if (confirmed == true && context.mounted) await notifier.removeFile(file.inputPath);
  }
}

typedef _FileEditResult = ({String outputPath, TranslationFormat format, TranslatorSpeed speed});

class _FileEditDialog extends StatefulWidget {
  const _FileEditDialog({required this.file, required this.detectFormats});

  final TranslatorStoredFile file;
  final Future<List<TranslationFormat>> Function(String) detectFormats;

  @override
  State<_FileEditDialog> createState() => _FileEditDialogState();
}

class _FileEditDialogState extends State<_FileEditDialog> {
  late final _output = TextEditingController(text: widget.file.outputPath);
  late final _formats = widget.detectFormats(widget.file.inputPath);
  String? _chosenFormat;
  late var _speed = widget.file.speed;

  @override
  void dispose() {
    _output.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    // A probe belongs to this particular file/dialog, not the shared tab state.
    // A fast close/reopen therefore cannot display the previous file's results.
    return FutureBuilder<List<TranslationFormat>>(
      future: _formats,
      builder: (context, snapshot) {
        final formats = snapshot.data ?? const <TranslationFormat>[];
        final loading = snapshot.connectionState != ConnectionState.done;
        final selectedId = _chosenFormat ?? widget.file.formatFeatureId;
        TranslationFormat? format;
        if (formats.length == 1) {
          format = formats.single;
        } else {
          for (final candidate in formats) {
            if (candidate.featureId == selectedId) {
              format = candidate;
              break;
            }
          }
        }
        final selectedFormat = format;
        final isSource = _output.text.trim().isNotEmpty &&
            p.equals(p.absolute(_output.text.trim()), p.absolute(widget.file.inputPath));
        return M3EDialogScaffold(
          title: l10n.translationEditScript,
          confirmLabel: l10n.commonConfirm,
          cancelLabel: l10n.commonCancel,
          confirmEnabled: selectedFormat != null && !isSource,
          onConfirm: () {
            if (selectedFormat != null && !isSource) {
              Navigator.of(context).pop((outputPath: _output.text, format: selectedFormat, speed: _speed));
            }
          },
          onCancel: () => Navigator.of(context).pop(),
          content: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              TextField(
                controller: _output,
                autocorrect: false,
                onChanged: (_) => setState(() {}),
                decoration: InputDecoration(
                  labelText: l10n.translationOutputPath,
                  errorText: isSource ? l10n.translationSameOutput : null,
                ),
              ),
              const SizedBox(height: 12),
              InputDecorator(
                decoration: InputDecoration(
                  labelText: l10n.translationFormat,
                  helperText: loading ? l10n.translationFormatLoading : null,
                  errorMaxLines: 3,
                  errorText: snapshot.hasError
                      ? l10n.translationOpenDocFailed('${snapshot.error}')
                      : (!loading && formats.isEmpty ? l10n.translationUnsupportedFormat : null),
                ),
                child: DropdownButtonHideUnderline(
                  child: DropdownButton<String>(
                    isExpanded: true,
                    items: [
                      for (final item in formats)
                        DropdownMenuItem(value: item.featureId, child: Text(item.name)),
                    ],
                    value: selectedFormat?.featureId,
                    hint: Text(l10n.translationSelectFormat),
                    onChanged: formats.length < 2 ? null : (value) => setState(() => _chosenFormat = value),
                  ),
                ),
              ),
              const SizedBox(height: 16),
              Text(l10n.translationSpeed, style: Theme.of(context).textTheme.labelMedium),
              const SizedBox(height: 8),
              M3EScope(
                child: M3EToggleButtonGroup(
                  type: M3EButtonGroupType.connected,
                  style: M3EButtonStyle.tonal,
                  size: M3EButtonSize.sm,
                  selectedIndex: _speed.index,
                  onSelectedIndexChanged: (index) {
                    if (index != null) setState(() => _speed = TranslatorSpeed.values[index]);
                  },
                  actions: [
                    M3EToggleButtonGroupAction(label: Text(l10n.translationSpeedNormal)),
                    M3EToggleButtonGroupAction(label: Text(l10n.translationSpeedFast)),
                    M3EToggleButtonGroupAction(label: Text(l10n.translationSpeedTurbo)),
                  ],
                ),
              ),
            ],
          ),
        );
      },
    );
  }
}
