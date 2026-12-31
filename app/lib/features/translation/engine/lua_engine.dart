import 'dart:async';
import 'dart:io';
import 'dart:isolate';

import 'package:dio/dio.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../model/translation_format.dart';
import 'engine_events.dart';
import 'lua_vm.dart';
import 'lua_worker.dart';
import 'translation_files.dart';

final translationEngineProvider = Provider<TranslationEngine>((ref) => LuaTranslationEngine());

class TranslationEngineConfig {
  const TranslationEngineConfig({
    required this.sourcePath,
    required this.targetPath,
    required this.feature,
    required this.speed,
    required this.preset,
    this.targetEncoding = 'auto',
    this.params = const {},
  });

  final String sourcePath;
  final String targetPath;
  final String feature;
  final String targetEncoding;
  final String speed;
  final Map<String, Object?> preset;
  final Map<String, Object?> params;

  Map<String, Object?> toWire() => {
        'source': sourcePath,
        'target': targetPath,
        'feature': feature,
        'targetEncoding': targetEncoding,
        'speed': speed,
        'preset': preset,
        'params': params,
      };
}

class TranslationCancellation {
  final _requests = <CancelToken>{};
  bool _cancelled = false;
  bool _committed = false;

  bool get isCancelled => _cancelled;

  bool cancel() {
    if (_committed || _cancelled) return false;
    _cancelled = true;
    for (final token in _requests) {
      token.cancel();
    }
    return true;
  }

  CancelToken _attach() {
    final token = CancelToken();
    if (_cancelled) {
      token.cancel();
    } else {
      _requests.add(token);
    }
    return token;
  }
}

abstract interface class TranslationEngine {
  Future<List<TranslationFormat>> detect(String path);

  Future<TranslationEngineResult> run(
    TranslationEngineConfig config,
    TranslationEngineSink sink,
    TranslationCancellation cancellation,
  );
}

/// Host for a Lua task. Only Lua decides what to translate, which requests to
/// issue and whether to apply or write. The host owns HTTP and file durability.
class LuaTranslationEngine implements TranslationEngine {
  LuaTranslationEngine({Dio? dio, Future<Map<String, String>> Function()? loadModules, this.libraryPath})
      : _dio = dio,
        _loadModules = loadModules ?? loadTranslationModules;

  final Dio? _dio;
  final Future<Map<String, String>> Function() _loadModules;
  final String? libraryPath;
  Map<String, String>? _cachedModules;

  Future<Map<String, String>> _modules() async =>
      _cachedModules ??= await _loadModules();

  String? get _libraryPath => libraryPath ?? Platform.environment['KIZUNA_LUA_LIBRARY'];

  @override
  Future<List<TranslationFormat>> detect(String path) async {
    final worker = await LuaWorker.spawn(await _modules(), libraryPath: _libraryPath);
    try {
      final reply = await worker.call('detect', path);
      if (reply is! List) throw const LuaException('Invalid format list from Lua');
      return [
        for (final value in reply)
          TranslationFormat.fromWire(_map(value)),
      ];
    } finally {
      await worker.close();
    }
  }

  @override
  Future<TranslationEngineResult> run(
    TranslationEngineConfig config,
    TranslationEngineSink sink,
    TranslationCancellation cancellation,
  ) async {
    LuaWorker? worker;
    final http = _dio ?? Dio();
    final key = config.preset['apiKey'];
    String safe(String text) {
      if (key is! String || key.isEmpty) return text;
      return text.replaceAll(key, '[redacted]').replaceAll(Uri.encodeComponent(key), '[redacted]');
    }
    try {
      if (cancellation.isCancelled) return const TranslationEngineResult.cancelled();
      final runtime = worker = await LuaWorker.spawn(
        await _modules(),
        libraryPath: _libraryPath,
        onEvent: (type, payload) {
          if (cancellation.isCancelled) return;
          switch ((type, payload)) {
            case ('log', [final String level, final String message]):
              sink.log(level, safe(message));
            case ('stat', final Map<String, Object?> stats):
              sink.stat(EngineStats.fromMap(stats));
            case ('progress', [final int current, final int total]):
              sink.progress(current, total);
          }
        },
      );
      if (cancellation.isCancelled) return const TranslationEngineResult.cancelled();
      var action = _map(await runtime.call('start', config.toWire()));
      for (var step = 0; step < 200000; step++) {
        if (cancellation.isCancelled) return const TranslationEngineResult.cancelled();
        switch (action['op']) {
          case 'done':
            if (action['cancelled'] == true) {
              return const TranslationEngineResult.cancelled();
            }
            return TranslationEngineResult(
              ok: action['ok'] == true,
              code: action['code'] as String? ?? '',
              error: safe(action['error'] as String? ?? ''),
              translated: action['translated'] as int? ?? 0,
              skipped: action['skipped'] as int? ?? 0,
              outputPath: action['outputPath'] as String?,
            );
          case 'batch':
            final batch = action['calls'];
            if (batch is! List || batch.isEmpty) throw const LuaException('Invalid translation batch');
            final calls = batch.map(_map).toList();
            final List<Object?> results;
            if (calls.every((call) => call['op'] == 'http')) {
              // Future.wait preserves Lua's request order even when a later
              // request completes first. Lua sets the batch size for the speed.
              results = await Future.wait(calls.map((call) => _post(http, call, cancellation)));
            } else if (calls.length == 1) {
              results = [await _documentCall(runtime, config, calls.single, cancellation)];
            } else {
              throw const LuaException('Document actions must be issued separately');
            }
            if (cancellation.isCancelled) return const TranslationEngineResult.cancelled();
            action = _map(await runtime.call('step', results));
          default:
            throw const LuaException('Unknown translation action');
        }
      }
      throw const LuaException('Translation step limit exceeded');
    } catch (error) {
      if (cancellation.isCancelled) return const TranslationEngineResult.cancelled();
      return TranslationEngineResult(ok: false, error: safe(error.toString()));
    } finally {
      // Do not close an injected client: it may be shared with another run.
      if (_dio == null) http.close(force: true);
      await worker?.close();
    }
  }

  Future<Map<String, Object?>> _documentCall(
    LuaWorker worker,
    TranslationEngineConfig config,
    Map<String, Object?> action,
    TranslationCancellation cancellation,
  ) async {
    try {
      return await _executeDocumentCall(worker, config, action, cancellation);
    } on LuaException catch (error) {
      return {'ok': false, 'error': error.message};
    } on FileSystemException catch (error) {
      return {'ok': false, 'error': '${error.message}: ${error.path ?? ''}'};
    } on FormatException catch (error) {
      return {'ok': false, 'error': error.message};
    }
  }

  Future<Map<String, Object?>> _executeDocumentCall(
    LuaWorker worker,
    TranslationEngineConfig config,
    Map<String, Object?> action,
    TranslationCancellation cancellation,
  ) async {
    switch (action['op']) {
      case 'applyDoc':
        return _map(await worker.call('apply', action['items']));
      case 'writeDoc':
        final encoded = await worker.call(
          'encode',
          action['targetEncoding'] ?? config.targetEncoding,
        );
        final (data, companion, suffix) = encoded as (TransferableTypedData, TransferableTypedData?, String?);
        if (cancellation.isCancelled) return {'ok': false};
        final bytes = data.materialize().asUint8List();
        await writeScriptOutput(
          sourcePath: config.sourcePath,
          targetPath: config.targetPath,
          bytes: bytes,
          sidecar: companion?.materialize().asUint8List(),
          sidecarSuffix: suffix,
          isCancelled: () => cancellation.isCancelled,
          onCommit: () => cancellation._committed = true,
        );
        return {'ok': !cancellation.isCancelled, 'outputPath': config.targetPath, 'bytes': bytes.length};
      default:
        throw const LuaException('Unknown document action');
    }
  }

  static Future<Map<String, Object?>> _post(
    Dio client, Map<String, Object?> action, TranslationCancellation cancellation,
  ) async {
    final url = Uri.tryParse(action['url'] as String? ?? '');
    if (url == null || !const {'http', 'https'}.contains(url.scheme) ||
        url.host.isEmpty || url.userInfo.isNotEmpty) {
      return {'ok': false, 'status': 0, 'error': 'invalid_endpoint'};
    }
    final timeout = Duration(seconds: ((action['timeout'] as num?)?.toInt() ?? 120).clamp(1, 600).toInt());
    final request = cancellation._attach();
    final timer = Timer(timeout, () => request.cancel('timeout'));
    try {
      final response = await client.postUri<String>(
        url,
        data: action['body'],
        cancelToken: request,
        options: Options(
          headers: action['headers'] as Map<String, Object?>?,
          responseType: ResponseType.plain,
          sendTimeout: timeout,
          receiveTimeout: timeout,
          followRedirects: false,
          validateStatus: (_) => true,
        ),
      );
      final status = response.statusCode ?? 0;
      return {'ok': status >= 200 && status < 300, 'status': status, 'body': response.data ?? ''};
    } on DioException catch (error) {
      // Never forward the request URL/headers or exception message: Gemini
      // gateways can represent the key in the URL rather than a header.
      return {
        'ok': false,
        'status': error.response?.statusCode ?? 0,
        'error': cancellation.isCancelled ? 'cancelled' : error.type.name,
      };
    } finally {
      timer.cancel();
      cancellation._requests.remove(request);
    }
  }

  static Map<String, Object?> _map(Object? value) {
    if (value is! Map<String, Object?>) throw const LuaException('Expected a Lua record');
    return value;
  }
}

class TranslationEngineResult {
  const TranslationEngineResult({
    required this.ok,
    this.code = '',
    this.error = '',
    this.translated = 0,
    this.skipped = 0,
    this.outputPath,
  }) : cancelled = false;

  const TranslationEngineResult.cancelled()
      : ok = false, cancelled = true, code = 'cancelled', error = '', translated = 0, skipped = 0, outputPath = null;

  final bool ok;
  final bool cancelled;
  final String code;
  final String error;
  final int translated;
  final int skipped;
  final String? outputPath;
}

abstract interface class TranslationEngineSink {
  void log(String level, String message);
  void stat(EngineStats stats);
  void progress(int current, int total);
}
