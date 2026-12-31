import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:kizuna_engine/l10n/app_localizations.dart';

class NameDialog extends StatefulWidget {
  final String prompt;
  final Future<void> Function(String value) onSubmit;
  final Future<void> Function()? onCancel;

  /// true 表示这是原版 GetYesNoMessage 的确认框：不显示输入框，
  /// 只给"是/否"两个按钮，回答由 onYesNo 以 1/0 提交。
  final bool yesNo;
  final Future<void> Function(bool yes)? onYesNo;

  /// 引擎 DIALOG[INPUTLIMIT] 的字符上限；0 表示不限。没有这个限制时，
  /// 宿主会让玩家输入超过原版字段长度的名字，存档写回时被截断。
  final int maxLength;

  /// 引擎输入框里已有的文本，作为初始内容。
  final String initialText;

  const NameDialog({
    super.key,
    required this.prompt,
    required this.onSubmit,
    this.onCancel,
    this.yesNo = false,
    this.onYesNo,
    this.maxLength = 0,
    this.initialText = '',
  });

  @override
  State<NameDialog> createState() => _NameDialogState();
}

class _NameDialogState extends State<NameDialog> {
  late final TextEditingController _controller =
      TextEditingController(text: widget.initialText);
  bool _busy = false;

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  Future<void> _submit(String value, {bool canceled = false}) async {
    if (_busy) {
      return;
    }
    setState(() {
      _busy = true;
    });
    try {
      if (canceled && widget.onCancel != null) {
        await widget.onCancel!();
      } else {
        await widget.onSubmit(value);
      }
    } finally {
      if (mounted) {
        setState(() {
          _busy = false;
        });
      }
    }
  }

  Future<void> _answer(bool yes) async {
    if (_busy) {
      return;
    }
    setState(() {
      _busy = true;
    });
    try {
      await widget.onYesNo?.call(yes);
    } finally {
      if (mounted) {
        setState(() {
          _busy = false;
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    return Positioned.fill(
      child: Container(
        color: const Color(0x99000000),
        alignment: Alignment.center,
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 360),
          child: Card(
            margin: const EdgeInsets.all(24),
            child: Padding(
              padding: const EdgeInsets.all(16),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: <Widget>[
                  Text(
                    widget.prompt.isEmpty
                        ? (widget.yesNo
                            ? l10n.commonConfirm
                            : l10n.playerNameHint)
                        : widget.prompt,
                    style: Theme.of(context).textTheme.titleMedium,
                  ),
                  const SizedBox(height: 12),
                  if (widget.yesNo)
                    Row(
                      mainAxisAlignment: MainAxisAlignment.end,
                      children: <Widget>[
                        TextButton(
                          onPressed: _busy ? null : () => _answer(false),
                          child: Text(l10n.commonNo),
                        ),
                        const SizedBox(width: 8),
                        FilledButton(
                          onPressed: _busy ? null : () => _answer(true),
                          child: Text(l10n.commonYes),
                        ),
                      ],
                    )
                  else ...<Widget>[
                    TextField(
                      controller: _controller,
                      autofocus: true,
                      enabled: !_busy,
                      inputFormatters: widget.maxLength > 0
                          ? <TextInputFormatter>[
                              LengthLimitingTextInputFormatter(
                                  widget.maxLength),
                            ]
                          : null,
                      decoration: InputDecoration(
                        hintText: l10n.playerNameHint,
                      ),
                      onSubmitted: (value) {
                        _submit(value.trim());
                      },
                    ),
                    const SizedBox(height: 12),
                    Row(
                      mainAxisAlignment: MainAxisAlignment.end,
                      children: <Widget>[
                        TextButton(
                          onPressed: _busy
                              ? null
                              : () {
                                  _submit('', canceled: true);
                                },
                          child: Text(l10n.commonCancel),
                        ),
                        const SizedBox(width: 8),
                        FilledButton(
                          onPressed: _busy
                              ? null
                              : () {
                                  _submit(_controller.text.trim());
                                },
                          child: Text(l10n.commonConfirm),
                        ),
                      ],
                    ),
                  ],
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }
}
