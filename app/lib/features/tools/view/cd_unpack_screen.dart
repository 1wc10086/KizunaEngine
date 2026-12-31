import 'package:flutter/material.dart';
import 'package:file_picker/file_picker.dart';
import 'package:kizuna_engine/l10n/app_localizations.dart';

import '../../../core/widgets/kizuna_loading.dart';
import '../../settings/view/widgets/kizuna_settings.dart';
import '../../translation/view/widgets/m3e_widgets.dart';
import '../viewmodel/cd_unpack_service.dart';

class CdUnpackScreen extends StatefulWidget {
  const CdUnpackScreen({super.key});
  @override
  State<CdUnpackScreen> createState() => _CdUnpackScreenState();
}

class _CdUnpackScreenState extends State<CdUnpackScreen> {
  final _input = TextEditingController();
  final _output = TextEditingController();
  String _format = 'auto';
  bool _running = false;

  @override
  void dispose() {
    _input.dispose();
    _output.dispose();
    super.dispose();
  }

  Future<void> _run() async {
    final l = AppLocalizations.of(context);
    if (_running || _input.text.trim().isEmpty || _output.text.trim().isEmpty) return;
    setState(() => _running = true);
    final navigator = Navigator.of(context, rootNavigator: true);
    // 用不可关闭的独立路由保持处理状态，后台 isolate 完成后再弹出结果。
    final route = DialogRoute<void>(
      context: context, barrierDismissible: false,
      builder: (_) => PopScope(canPop: false, child: AlertDialog(
        title: Text(l.cdProcessing),
        content: Center(heightFactor: 1, child: KizunaLoadingIndicator(
          semanticsLabel: l.cdProcessing)),
      )),
    );
    navigator.push(route);
    String result;
    try {
      final duration = await CdUnpackService().run(
        _input.text.trim(), _output.text.trim(), _format);
      result = '${(duration.inMilliseconds / 1000).toStringAsFixed(2)}s';
    } catch (error) {
      result = '${l.commonError}: $error';
    } finally {
      navigator.removeRoute(route);
      if (mounted) setState(() => _running = false);
    }
    if (!mounted) return;
    await showDialog<void>(context: context,
      builder: (_) => AlertDialog(content: Text(result)));
  }

  Future<void> _pick(bool directory) async {
    final path = directory
      ? await FilePicker.getDirectoryPath()
      : (await FilePicker.pickFile())?.path;
    if (mounted && path != null) {
      setState(() => (directory ? _output : _input).text = path);
    }
  }

  @override
  Widget build(BuildContext context) {
    final l = AppLocalizations.of(context);
    return Scaffold(
      appBar: AppBar(title: Text(l.cdTitle)),
      body: ListView(padding: const EdgeInsets.all(16), children: [
        KizunaElevatedCard(padding: const EdgeInsets.all(20), child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            M3ESelectField<String>(
              items: [
                (value: 'auto', label: l.cdAuto),
                for (final format in ['ISO', 'MDF/MDS', 'BIN/CUE', 'IMG/CCD', 'RAW', 'HDI', 'HDM'])
                  (value: format, label: format),
              ],
              value: _format, hintText: l.cdFormat, enabled: !_running,
              onChanged: (value) => setState(() => _format = value),
            ),
            const SizedBox(height: 16),
            for (final (controller, label, directory) in [
              (_input, l.cdInput, false), (_output, l.cdOutput, true),
            ]) ...[
              TextField(controller: controller, enabled: !_running,
                onChanged: (_) => setState(() {}),
                decoration: InputDecoration(filled: true, labelText: label,
                  suffixIcon: IconButton(icon: const Icon(Icons.folder_open),
                    onPressed: _running ? null : () => _pick(directory)))),
              const SizedBox(height: 16),
            ],
            Align(alignment: Alignment.centerRight,
              child: FilledButton(onPressed: _running || _input.text.trim().isEmpty || _output.text.trim().isEmpty
                  ? null : _run, child: Text(l.cdRun))),
          ],
        )),
      ]),
    );
  }
}
