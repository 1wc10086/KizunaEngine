import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kizuna_engine/l10n/app_localizations.dart';

import '../../../../core/settings/settings.dart';
import '../../viewmodel/translation_notifier.dart';
import '../translation_screen.dart';
import '../widgets/kizuna_card.dart';
import '../widgets/m3e_widgets.dart';

/// 预设 tab：模型预设列表 + 右下角 "+" 图标 FAB。
///
/// 卡片样式完全照 FlClash 配置页的 ProfileItem：
/// * FlClash 的两行流量信息改成"接口类型"和"模型"两行；
/// * 右上角是「⋮」菜单（M3E Menus），含"编辑/删除"；
/// * 删除走二次确认弹窗。
class PresetsTab extends ConsumerStatefulWidget {
  const PresetsTab({super.key});

  @override
  ConsumerState<PresetsTab> createState() => _PresetsTabState();
}

class _PresetsTabState extends ConsumerState<PresetsTab> {
  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    final state = ref.watch(translationProvider);
    final notifier = ref.read(translationProvider.notifier);
    final colors = Theme.of(context).colorScheme;
    return Scaffold(
      backgroundColor: Colors.transparent,
      floatingActionButton: FloatingActionButton(
        heroTag: 'translation-add-preset',
        tooltip: l10n.translationAddPreset,
        backgroundColor: colors.secondaryContainer,
        foregroundColor: colors.onSecondaryContainer,
        onPressed: state.isRunning ? null : () => unawaited(_editPreset(context, ref, null, l10n)),
        child: const Icon(Icons.add),
      ),
      body: state.presets.isEmpty
          ? TranslationEmptyHint(
              icon: Icons.smart_toy_outlined,
              text: l10n.translationNoConfigPreset,
            )
          : ListView.separated(
              key: const PageStorageKey('translation-presets'),
              padding: const EdgeInsets.fromLTRB(16, 16, 16, 96),
              itemCount: state.presets.length,
              separatorBuilder: (_, __) => const SizedBox(height: kCardGap),
              itemBuilder: (context, index) {
                final preset = state.presets[index];
                final selected =
                    preset.id == state.selectedPresetId;
                return KizunaCard(
                  isSelected: selected,
                  onPressed: state.isRunning
                      ? null
                      : () => notifier.selectPreset(preset.id),
                  child: KizunaCardBody(
                    title: preset.name,
                    lines: <KizunaCardLine>[
                      KizunaCardLine(
                        icon: Icons.api_outlined,
                        label: l10n.translationPresetCardApi,
                        value: apiKindLabel(l10n, preset.apiKind),
                      ),
                      KizunaCardLine(
                        icon: Icons.memory_outlined,
                        label: l10n.translationPresetCardModel,
                        value: preset.model.isEmpty ? '—' : preset.model,
                      ),
                    ],
                    trailing: M3EOverflowMenu(
                      enabled: !state.isRunning,
                      items: <M3EMenuAction>[
                        M3EMenuAction(
                          label: l10n.translationEditPreset,
                          icon: Icons.edit_outlined,
                          onPressed: () =>
                              unawaited(_editPreset(context, ref, preset, l10n)),
                        ),
                        M3EMenuAction(
                          label: l10n.translationDeletePreset,
                          icon: Icons.delete_outline,
                          danger: true,
                          onPressed: () => unawaited(
                            _confirmDeletePreset(context, ref, preset, l10n),
                          ),
                        ),
                      ],
                    ),
                  ),
                );
              },
            ),
    );
  }

  /// 添加/编辑预设弹窗。
  Future<void> _editPreset(
    BuildContext context,
    WidgetRef ref,
    TranslatorPreset? existing,
    AppLocalizations l10n,
  ) async {
    final result = await showDialog<TranslatorPreset>(
      context: context,
      builder: (_) => _PresetDialog(existing: existing),
    );
    if (result == null || !context.mounted) {
      return;
    }
    final notifier = ref.read(translationProvider.notifier);
    if (existing == null) {
      await notifier.addPreset(result);
    } else {
      await notifier.updatePreset(result);
    }
  }

  Future<void> _confirmDeletePreset(
    BuildContext context,
    WidgetRef ref,
    TranslatorPreset preset,
    AppLocalizations l10n,
  ) async {
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (dialogContext) => M3EDialogScaffold(
        title: l10n.translationDeletePresetTitle,
        content: Text(l10n.translationDeletePresetBody),
        confirmLabel: l10n.commonConfirm,
        cancelLabel: l10n.commonCancel,
        danger: true,
        onConfirm: () => Navigator.of(dialogContext).pop(true),
        onCancel: () => Navigator.of(dialogContext).pop(false),
      ),
    );
    if (confirmed == true && context.mounted) {
      await ref.read(translationProvider.notifier).removePreset(preset.id);
    }
  }
}

/// 接口类型 → 文案。
String apiKindLabel(AppLocalizations l10n, TranslatorApiKind kind) =>
    switch (kind) {
      TranslatorApiKind.openAiChat => l10n.translationApiOpenAIChat,
      TranslatorApiKind.openAiResponses => l10n.translationApiOpenAIResponses,
      TranslatorApiKind.anthropicMessages => l10n.translationApiAnthropic,
      TranslatorApiKind.googleGemini => l10n.translationApiGemini,
    };

/// 编辑预设弹窗。
///
/// 字段：名称 / 接口类型（M3E Menus 的下拉）/ Base URL / 模型 / Key。
/// 确认、取消两个按钮用 M3E Buttons（由 [M3EDialogScaffold] 统一封装）。
class _PresetDialog extends StatefulWidget {
  const _PresetDialog({required this.existing});

  final TranslatorPreset? existing;

  @override
  State<_PresetDialog> createState() => _PresetDialogState();
}

class _PresetDialogState extends State<_PresetDialog> {
  late final TextEditingController _name =
      TextEditingController(text: widget.existing?.name ?? '');
  late final TextEditingController _baseUrl =
      TextEditingController(text: widget.existing?.baseUrl ?? '');
  late final TextEditingController _model =
      TextEditingController(text: widget.existing?.model ?? '');
  late final TextEditingController _apiKey =
      TextEditingController(text: widget.existing?.apiKey ?? '');
  late TranslatorApiKind _apiKind =
      widget.existing?.apiKind ?? TranslatorApiKind.openAiChat;

  @override
  void dispose() {
    _name.dispose();
    _baseUrl.dispose();
    _model.dispose();
    _apiKey.dispose();
    super.dispose();
  }

  void _submit() {
    final name = _name.text.trim();
    // 名称是卡片和下拉框里唯一能看的内容，空名字等于一个选不中的选项。
    if (name.isEmpty) {
      return;
    }
    Navigator.of(context).pop(TranslatorPreset(
      // 新建时用时间戳当 id：预设没有服务端，本地唯一即可。
      id: widget.existing?.id ??
          DateTime.now().microsecondsSinceEpoch.toString(),
      name: name,
      apiKind: _apiKind,
      baseUrl: _baseUrl.text.trim(),
      model: _model.text.trim(),
      apiKey: _apiKey.text.trim(),
    ));
  }

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    return StatefulBuilder(
      builder: (context, setLocalState) {
        return M3EDialogScaffold(
          title: widget.existing == null
              ? l10n.translationAddPreset
              : l10n.translationEditPreset,
          confirmLabel: l10n.commonConfirm,
          cancelLabel: l10n.commonCancel,
          confirmEnabled: _name.text.trim().isNotEmpty,
          onConfirm: _submit,
          onCancel: () => Navigator.of(context).pop(),
          content: Column(
            mainAxisSize: MainAxisSize.min,
            children: <Widget>[
              TextField(
                controller: _name,
                autofocus: true,
                decoration: InputDecoration(
                  labelText: l10n.translationPresetName,
                  hintText: l10n.translationPresetNameHint,
                ),
                onChanged: (_) => setLocalState(() {}),
              ),
              const SizedBox(height: 12),
              // 接口类型用 M3E Menus 的下拉菜单；标签走 InputDecorator
              // 以保持与 TextField 相同的视觉节奏。
              InputDecorator(
                decoration: InputDecoration(
                  labelText: l10n.translationApiSpec,
                ),
                child: M3ESelectField<TranslatorApiKind>(
                  items: <({TranslatorApiKind value, String label})>[
                    for (final kind in TranslatorApiKind.values)
                      (value: kind, label: apiKindLabel(l10n, kind)),
                  ],
                  value: _apiKind,
                  hintText: l10n.translationPresetApiHint,
                  onChanged: (kind) => setLocalState(() => _apiKind = kind),
                ),
              ),
              const SizedBox(height: 12),
              TextField(
                controller: _baseUrl,
                keyboardType: TextInputType.url,
                decoration: InputDecoration(
                  labelText: l10n.translationBaseUrl,
                  hintText: l10n.translationBaseUrlHint,
                ),
              ),
              const SizedBox(height: 12),
              TextField(
                controller: _model,
                decoration: InputDecoration(
                  labelText: l10n.translationModel,
                  hintText: l10n.translationModelHint,
                ),
              ),
              const SizedBox(height: 12),
              TextField(
                controller: _apiKey,
                obscureText: true,
                decoration: InputDecoration(
                  labelText: l10n.translationApiKey,
                  hintText: l10n.translationApiKeyHint,
                ),
              ),
            ],
          ),
        );
      },
    );
  }
}
