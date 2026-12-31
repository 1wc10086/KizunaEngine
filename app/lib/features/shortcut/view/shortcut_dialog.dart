import 'dart:async';
import 'dart:io';

import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kizuna_engine/l10n/app_localizations.dart';
import 'package:m3e_core/m3e_core.dart';
import 'package:path/path.dart' as p;

import '../../../core/bridge/engine_bridge.dart';
import '../../translation/view/widgets/m3e_widgets.dart';
import '../viewmodel/shortcut_notifier.dart';

/// 弹出"创建快捷方式"弹窗。返回后视图按结果给用户提示，
/// 弹窗本身不持有 ScaffoldMessenger 的生命周期。
Future<void> showCreateShortcutDialog(
  BuildContext context,
  ScanEntry entry,
) {
  return showDialog<void>(
    context: context,
    builder: (dialogContext) => _CreateShortcutDialog(entry: entry),
  );
}

/// 创建快捷方式弹窗：选图标（相册）+ 自定义名称 + 关闭/添加。
///
/// 按钮用 m3e_core（与全应用对话框的 M3EDialogScaffold 同一套排布：
/// 左 M3ETextButton 关闭、右 M3EFilledButton 添加）；没复用那个现成
/// 外壳，是因为这里需要提交中禁用按钮、成功后才关弹窗，回调签名
/// （同步 VoidCallback）表达不了这条异步路径。
class _CreateShortcutDialog extends ConsumerStatefulWidget {
  const _CreateShortcutDialog({required this.entry});

  final ScanEntry entry;

  @override
  ConsumerState<_CreateShortcutDialog> createState() =>
      _CreateShortcutDialogState();
}

class _CreateShortcutDialogState extends ConsumerState<_CreateShortcutDialog> {
  // 打开时全选游戏名：直接打字替换、或方向键微调都自然；不预选的话
  // 第一个按键会把光标挤到中间，改名体验很别扭。
  // 用 fromValue 而不是命名构造参数：与 player _EnginePromptKeyboard
  // 的既有写法一致，TextSelection 按 UTF-16 码元长算（String.length）。
  late final TextEditingController _nameController =
      TextEditingController.fromValue(
    TextEditingValue(
      text: widget.entry.name,
      selection: TextSelection(
        baseOffset: 0,
        extentOffset: widget.entry.name.length,
      ),
    ),
  );

  /// 用户从相册选的图标；为空时依次用游戏封面、默认图标（见 _iconPreview）。
  String? _pickedIconPath;

  @override
  void dispose() {
    _nameController.dispose();
    super.dispose();
  }

  /// 原生 BitmapFactory 能解的子集；其余格式选进来也只会显示默认图标，
  /// 不如在选完时就告诉用户换一张。
  static const Set<String> _supportedIconExts = <String>{
    '.png',
    '.jpg',
    '.jpeg',
    '.webp',
    '.bmp',
  };

  Future<void> _pickIcon() async {
    // 与项目其他页面一致（cd 解包页）的 file_picker 静态入口：
    // 按图片类型过滤的变体依赖平台实现差异，先选后验扩展名更稳。
    final path = (await FilePicker.pickFile())?.path;
    if (!mounted || path == null || path.isEmpty) {
      return;
    }
    if (!_supportedIconExts.contains(p.extension(path).toLowerCase())) {
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content:
              Text(AppLocalizations.of(context).shortcutIconUnsupported),
        ),
      );
      return;
    }
    setState(() => _pickedIconPath = path);
  }

  String? get _effectiveIconPath {
    if (_pickedIconPath != null && _pickedIconPath!.isNotEmpty) {
      return _pickedIconPath;
    }
    return widget.entry.coverPath.isEmpty ? null : widget.entry.coverPath;
  }

  Future<void> _create() async {
    final l10n = AppLocalizations.of(context);
    final messenger = ScaffoldMessenger.of(context);
    final navigator = Navigator.of(context);
    final typed = _nameController.text.trim();
    final ok = await ref.read(shortcutProvider.notifier).create(
          name: typed.isEmpty ? widget.entry.name : typed,
          dir: widget.entry.directory,
          iconPath: _effectiveIconPath,
        );
    if (!mounted) {
      return;
    }
    if (ok) {
      // 先关弹窗再提示：提示挂在底层 Scaffold 上，弹窗盖着时看不见。
      navigator.pop();
      messenger.showSnackBar(SnackBar(content: Text(l10n.shortcutCreated)));
    } else {
      messenger.showSnackBar(
        SnackBar(content: Text(l10n.shortcutCreateFailed)),
      );
    }
  }

  Widget _iconPreview(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final path = _effectiveIconPath;
    Widget fallback() => Icon(
          Icons.sports_esports_outlined,
          size: 36,
          color: scheme.onPrimaryContainer,
        );
    if (path == null || path.isEmpty) {
      return fallback();
    }
    return Image.file(
      File(path),
      width: 72,
      height: 72,
      fit: BoxFit.cover,
      // 图标按钮只有 72dp：按展示宽解码即可（与 GameCard 同理）。
      cacheWidth: 216,
      errorBuilder: (context, error, stackTrace) => fallback(),
    );
  }

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    final busy = ref.watch(shortcutProvider);
    return AlertDialog(
      title: Text(l10n.shortcutTitle),
      content: Column(
        mainAxisSize: MainAxisSize.min,
        children: <Widget>[
          // 图标按钮：正在显示的图标就是按钮本身，点它跳相册选图。
          SizedBox(
            width: 72,
            height: 72,
            child: IconButton(
              tooltip: l10n.shortcutPickIcon,
              onPressed: busy ? null : _pickIcon,
              style: IconButton.styleFrom(
                backgroundColor:
                    Theme.of(context).colorScheme.primaryContainer,
                foregroundColor:
                    Theme.of(context).colorScheme.onPrimaryContainer,
                shape: RoundedRectangleBorder(
                  borderRadius: BorderRadius.circular(16),
                ),
                padding: EdgeInsets.zero,
              ),
              icon: _iconPreview(context),
            ),
          ),
          const SizedBox(height: 16),
          TextField(
            controller: _nameController,
            autofocus: false,
            textInputAction: TextInputAction.done,
            onSubmitted: busy
                ? null
                : (_) {
                    unawaited(_create());
                  },
            decoration: InputDecoration(
              filled: true,
              labelText: l10n.shortcutNameLabel,
            ),
          ),
        ],
      ),
      actionsPadding: const EdgeInsets.fromLTRB(16, 0, 16, 16),
      actions: <Widget>[
        M3EScope(
          child: Row(
            mainAxisAlignment: MainAxisAlignment.end,
            children: <Widget>[
              M3ETextButton(
                onPressed:
                    busy ? null : () => Navigator.of(context).pop(),
                child: Text(l10n.commonClose),
              ),
              const SizedBox(width: 8),
              M3EFilledButton(
                onPressed: busy ? null : _create,
                child: Text(l10n.shortcutAdd),
              ),
            ],
          ),
        ),
      ],
    );
  }
}
