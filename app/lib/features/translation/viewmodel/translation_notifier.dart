import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:path/path.dart' as p;

import '../../../core/settings/settings.dart';
import '../engine/engine_events.dart';
import '../engine/lua_engine.dart';
import '../model/translation_errors.dart';
import '../model/translation_format.dart';
import '../model/translation_state.dart';

/// Owns user configuration and task state. Files, network and Lua are behind
/// the service; the view only supplies input and renders state and events.
class TranslationNotifier extends Notifier<TranslationState> {
  TranslationCancellation? _task;
  Future<void>? _loading;
  Future<void> _saved = Future<void>.value();

  SettingsRepository get _repo => ref.read(settingsRepositoryProvider);
  TranslationEngine get _engine => ref.read(translationEngineProvider);

  @override
  TranslationState build() {
    ref.onDispose(() => _task?.cancel());
    return const TranslationState();
  }

  Future<void> ensureLoaded() async {
    if (!state.loaded) await (_loading ??= _load());
  }

  Future<void> _load() async {
    try {
      final stored = await _repo.loadTranslatorSettings();
      if (!ref.mounted) return;
      state = state.copyWith(
        loaded: true,
        files: stored.recentFiles,
        selectedFile: stored.recentFiles.isEmpty ? -1 : 0,
        presets: stored.presets,
        selectedPresetId: stored.presets.isEmpty ? '' : stored.presets.first.id,
        parameters: stored.parameters,
      );
    } catch (error) {
      if (ref.mounted) state = state.copyWith(error: '$error');
    } finally {
      _loading = null;
    }
  }

  Future<void> _persist() {
    final repo = _repo;
    final settings = TranslatorSettings(
      presets: state.presets,
      parameters: state.parameters,
      recentFiles: state.files,
    );
    // Queue snapshots so fast changes (e.g. selecting a speed then editing a
    // preset) cannot finish saving out of order.
    _saved = _saved.then((_) async {
      try {
        await repo.saveTranslatorSettings(settings);
      } catch (error) {
        if (ref.mounted) state = state.copyWith(error: '$error');
      }
    });
    return _saved;
  }

  void selectFile(int index) {
    if (state.isRunning || index < 0 || index >= state.files.length) return;
    state = state.copyWith(selectedFile: index);
  }

  void selectPreset(String id) {
    if (!state.isRunning) state = state.copyWith(selectedPresetId: id);
  }

  Future<List<TranslationFormat>> detectFormats(String inputPath) => _engine.detect(inputPath);

  Future<void> addFile(String inputPath) async {
    final path = inputPath.trim();
    if (path.isEmpty || state.isRunning) return;
    await ensureLoaded();
    if (!ref.mounted || !state.loaded || state.isRunning) return;
    final existing = state.files.indexWhere((file) => file.inputPath == path);
    if (existing != -1) {
      selectFile(existing);
      return;
    }
    // Preselect only an unambiguous format. Errors stay visible in Edit and
    // Start, so a temporarily unavailable drive can still be configured.
    List<TranslationFormat> formats;
    try {
      formats = await detectFormats(path);
    } catch (_) {
      formats = const [];
    }
    if (!ref.mounted || state.isRunning) return;
    final duplicate = state.files.indexWhere((file) => file.inputPath == path);
    if (duplicate != -1) {
      selectFile(duplicate);
      return;
    }
    final format = formats.length == 1 ? formats.single : null;
    final entry = TranslatorStoredFile(
      inputPath: path,
      outputPath: defaultOutputPath(path),
      formatFeatureId: format?.featureId ?? '',
      formatName: format?.name ?? '',
    );
    final files = [...state.files, entry];
    state = state.copyWith(files: files, selectedFile: files.length - 1);
    await _persist();
  }

  Future<void> updateFile(
    String inputPath, {
    required String outputPath,
    required TranslationFormat format,
    required TranslatorSpeed speed,
  }) async {
    if (state.isRunning) return;
    final index = state.files.indexWhere((file) => file.inputPath == inputPath);
    if (index == -1) return;
    final files = state.files.toList();
    files[index] = files[index].copyWith(
      outputPath: outputPath.trim().isEmpty ? defaultOutputPath(inputPath) : outputPath.trim(),
      formatFeatureId: format.featureId,
      formatName: format.name,
      speed: speed,
    );
    state = state.copyWith(files: files);
    await _persist();
  }

  Future<void> removeFile(String inputPath) async {
    if (state.isRunning) return;
    final original = state.files.indexWhere((file) => file.inputPath == inputPath);
    if (original < 0) return;
    final selectedPath = state.file?.inputPath;
    final files = state.files.toList()..removeAt(original);
    final index = files.indexWhere((file) => file.inputPath == selectedPath);
    state = state.copyWith(files: files, selectedFile: index >= 0 ? index : (files.isEmpty ? -1 : 0));
    await _persist();
  }

  Future<void> addPreset(TranslatorPreset preset) async {
    await ensureLoaded();
    if (!ref.mounted || !state.loaded || state.isRunning) return;
    state = state.copyWith(
      presets: [...state.presets, preset],
      selectedPresetId: state.selectedPresetId.isEmpty ? preset.id : state.selectedPresetId,
    );
    await _persist();
  }

  Future<void> updatePreset(TranslatorPreset preset) async {
    if (state.isRunning) return;
    state = state.copyWith(
      presets: state.presets.map((item) => item.id == preset.id ? preset : item).toList(),
    );
    await _persist();
  }

  Future<void> removePreset(String id) async {
    if (state.isRunning) return;
    final presets = state.presets.where((item) => item.id != id).toList();
    state = state.copyWith(
      presets: presets,
      selectedPresetId: state.selectedPresetId == id
          ? (presets.isEmpty ? '' : presets.first.id)
          : state.selectedPresetId,
    );
    await _persist();
  }

  Future<bool> start() async {
    if (state.isRunning) return false;
    final file = state.file;
    final preset = state.preset;
    if (file == null || preset == null) {
      state = state.copyWith(error: file == null ? TranslationErrorCode.noFile : TranslationErrorCode.noPreset);
      return false;
    }
    if (p.equals(p.absolute(file.inputPath), p.absolute(file.outputPath))) {
      state = state.copyWith(error: TranslationErrorCode.sameOutput);
      return false;
    }

    final task = _task = TranslationCancellation();
    state = state.copyWith(
      isRunning: true,
      jobState: TranslationJobState.running,
      progress: 0,
      progressText: 'starting',
      promptTokens: 0,
      completionTokens: 0,
      requests: 0,
      failed: 0,
      elapsedMs: 0,
      unitsPerSecond: 0,
      logs: _append(state.logs, 'info', 'started', p.basename(file.inputPath)),
      error: '',
      clearLastOk: true,
    );
    var feature = file.formatFeatureId;
    var preparedFile = file;
    try {
      final engine = _engine;
      final params = state.parameters.toJson();
      if (feature.isEmpty) {
        final formats = await engine.detect(file.inputPath);
        if (!_active(task)) return true;
        if (task.isCancelled) {
          _finish(task, const TranslationEngineResult.cancelled());
          return true;
        }
        if (formats.length != 1) {
          final code = formats.isEmpty ? TranslationErrorCode.unsupportedFormat : TranslationErrorCode.noFormat;
          state = state.copyWith(error: code);
          _finish(task, TranslationEngineResult(ok: false, error: code));
          return false;
        }
        final detected = formats.single;
        feature = detected.featureId;
        preparedFile = file.copyWith(formatFeatureId: feature, formatName: detected.name);
      }
      final result = await engine.run(
        TranslationEngineConfig(
          sourcePath: file.inputPath,
          targetPath: file.outputPath,
          feature: feature,
          speed: file.speed.name,
          preset: {
            'apiKind': preset.apiKind.wireName,
            'baseUrl': preset.baseUrl,
            'model': preset.model,
            'apiKey': preset.apiKey,
          },
          params: params,
        ),
        _NotifierSink(this, task),
        task,
      );
      if (!_active(task)) return true;
      _finish(task, result);
      if (result.ok) {
        final files = [preparedFile, ...state.files.where((item) => item.inputPath != file.inputPath)];
        state = state.copyWith(files: files, selectedFile: 0);
        await _persist();
      }
    } catch (error) {
      if (_active(task)) {
        _finish(task, task.isCancelled
            ? const TranslationEngineResult.cancelled()
            : TranslationEngineResult(ok: false, error: '$error'));
      }
    }
    return true;
  }

  bool _active(TranslationCancellation task) => ref.mounted && identical(_task, task);

  Future<void> cancel() async {
    if (_task?.cancel() != true) return;
    state = state.copyWith(logs: _append(state.logs, 'warn', 'canceling'));
  }

  void _finish(TranslationCancellation task, TranslationEngineResult result) {
    if (!_active(task)) return;
    _task = null;
    final job = result.cancelled
        ? TranslationJobState.canceled
        : (result.ok ? TranslationJobState.done : TranslationJobState.failed);
    final detail = switch (result.code) {
      'auth_failed' || 'endpoint_not_found' || 'all_failed' || 'invalid_config' => result.code,
      _ => result.error,
    };
    final logCode = switch ((result.cancelled, result.ok, result.code)) {
      (true, _, _) => 'canceled',
      (_, true, 'no_translatable') => 'noTranslatable',
      (_, true, _) => 'finishOk',
      _ => 'failed',
    };
    state = state.copyWith(
      jobState: job,
      isRunning: false,
      progress: result.ok ? 1 : state.progress,
      progressText: result.ok ? 'finished' : (state.progressText == 'starting' ? '' : state.progressText),
      lastOk: result.ok,
      logs: _append(
        state.logs,
        result.cancelled ? 'warn' : (result.ok ? 'info' : 'error'),
        logCode,
        detail,
      ),
    );
  }

  void clearError() {
    if (state.error.isNotEmpty) state = state.copyWith(error: '');
  }

  static String defaultOutputPath(String inputPath) {
    final filename = p.basename(inputPath);
    final extension = filename.toLowerCase().endsWith('.json') ? p.extension(filename, 2) : p.extension(filename);
    final stem = filename.substring(0, filename.length - extension.length);
    return p.join(p.dirname(inputPath), '$stem.zh$extension');
  }

  static List<TranslationLog> _append(List<TranslationLog> logs, String level, String code, [String detail = '']) {
    final now = DateTime.now();
    final time = [now.hour, now.minute, now.second].map((value) => '$value'.padLeft(2, '0')).join(':');
    return [
      ...logs.skip(logs.length > 499 ? logs.length - 499 : 0),
      TranslationLog(time: time, level: level, code: code, detail: detail),
    ];
  }
}

class _NotifierSink implements TranslationEngineSink {
  _NotifierSink(this._owner, this._task);

  final TranslationNotifier _owner;
  final TranslationCancellation _task;

  @override
  void log(String level, String message) {
    if (!_owner._active(_task)) return;
    final state = _owner.state;
    _owner.state = state.copyWith(logs: TranslationNotifier._append(state.logs, level, 'raw', message));
  }

  @override
  void progress(int current, int total) {
    if (!_owner._active(_task) || total <= 0) return;
    _owner.state = _owner.state.copyWith(
      progress: (current / total).clamp(0.0, 1.0).toDouble(),
      progressText: '$current/$total',
    );
  }

  @override
  void stat(EngineStats stats) {
    if (!_owner._active(_task)) return;
    _owner.state = _owner.state.copyWith(
      promptTokens: stats.promptTokens,
      completionTokens: stats.completionTokens,
      requests: stats.requests,
      failed: stats.failed,
      elapsedMs: stats.elapsedMs,
      unitsPerSecond: stats.unitsPerSecond,
    );
  }
}

final translationProvider = NotifierProvider<TranslationNotifier, TranslationState>(TranslationNotifier.new);
