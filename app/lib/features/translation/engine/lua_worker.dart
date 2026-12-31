import 'dart:async';
import 'dart:io';
import 'dart:isolate';

import 'package:flutter/services.dart' show AssetManifest, rootBundle;

import 'lua_vm.dart';
import 'translation_files.dart';

const _assetPrefix = 'assets/lua/';

Future<Map<String, String>> loadTranslationModules() async {
  final manifest = await AssetManifest.loadFromAssetBundle(rootBundle);
  final paths = manifest.listAssets().where(
        (path) => path.startsWith(_assetPrefix) && path.endsWith('.lua'),
      );
  final modules = Map.fromEntries(await Future.wait(paths.map((path) async {
    final name = path.substring(_assetPrefix.length, path.length - 4);
    return MapEntry(name.replaceAll('/', '.'), await rootBundle.loadString(path));
  })));
  if (!modules.containsKey('translation_host') || !modules.containsKey('codec.registry')) {
    throw const LuaException('The translation assets are missing from the application bundle');
  }
  return modules;
}

/// Binds platform primitives without giving the script access to platform APIs.
/// The same loader is used by CI's in-process codec fixtures.
LuaVm openTranslationVm(
  Map<String, String> modules, {
  String? libraryPath,
  void Function(String, Object?)? emit,
}) {
  final vm = LuaVm(libraryPath: libraryPath);
  final clock = Stopwatch()..start();
  try {
    vm.installHost({
      ...luaDataPrimitives,
      'now_ms': (vm) {
        vm.push(clock.elapsedMilliseconds);
        return 1;
      },
      'log': (vm) {
        emit?.call('log', [vm.string(1), vm.string(2)]);
        return 0;
      },
      'stat': (vm) {
        emit?.call('stat', vm.read(1));
        return 0;
      },
      'progress': (vm) {
        emit?.call('progress', [vm.integer(1), vm.integer(2)]);
        return 0;
      },
    });
    for (final entry in modules.entries) {
      vm.preload(entry.key, entry.value);
    }
    vm.loadModule('translation_host', 'translator');
    vm.call<void>('translator', 'verify', const [], (_, _) {}, results: 0);
    return vm;
  } catch (_) {
    vm.close();
    rethrow;
  }
}

/// One task/format probe per isolate. Only data crosses the ports: Lua state,
/// Dart FFI callbacks and the document all stay on the worker that owns them.
class LuaWorker {
  LuaWorker._(this._isolate, this._events, this._replies);

  final Isolate _isolate;
  final ReceivePort _events;
  final StreamIterator<Object?> _replies;
  late final SendPort _commands;

  static Future<LuaWorker> spawn(
    Map<String, String> modules, {
    String? libraryPath,
    void Function(String, Object?)? onEvent,
  }) async {
    final events = ReceivePort();
    final replies = StreamIterator<Object?>(events.where((message) {
      if (message case (final String type, final payload)) {
        if (const {'log', 'stat', 'progress'}.contains(type)) {
          onEvent?.call(type, payload);
          return false;
        }
      }
      return true;
    }));
    Isolate? isolate;
    try {
      isolate = await Isolate.spawn(
        _runLuaWorker,
        (events.sendPort, modules, libraryPath),
        onError: events.sendPort,
        onExit: events.sendPort,
        debugName: 'kizuna-lua',
      );
      final worker = LuaWorker._(isolate, events, replies);
      worker._commands = await worker._reply() as SendPort;
      return worker;
    } catch (_) {
      isolate?.kill(priority: Isolate.immediate);
      await replies.cancel();
      events.close();
      rethrow;
    }
  }

  Future<Object?> call(String command, [Object? data]) async {
    _commands.send((command, data));
    return _reply();
  }

  Future<Object?> _reply() async {
    if (!await _replies.moveNext()) throw const LuaException('Translation worker closed');
    return switch (_replies.current) {
      ('ok', final value) => value,
      ('error', final String message) => throw LuaException(message),
      [final String message, _] => throw LuaException(message),
      _ => throw const LuaException('Translation worker exited unexpectedly'),
    };
  }

  Future<void> close() async {
    try {
      await call('close').timeout(const Duration(seconds: 3));
    } catch (_) {
      _isolate.kill(priority: Isolate.immediate);
    } finally {
      await _replies.cancel();
      _events.close();
    }
  }
}

Future<void> _runLuaWorker((SendPort, Map<String, String>, String?) input) async {
  final (events, modules, libraryPath) = input;
  final commands = ReceivePort();
  LuaVm? vm;
  try {
    final runtime = vm = openTranslationVm(
      modules,
      libraryPath: libraryPath,
      emit: (type, payload) => events.send((type, payload)),
    );
    events.send(('ok', commands.sendPort));
    await for (final message in commands.cast<(String, Object?)>()) {
      final (command, data) = message;
      if (command == 'close') {
        runtime.close();
        events.send(('ok', null));
        return;
      }
      try {
        final result = await _execute(runtime, command, data);
        events.send(('ok', result));
      } catch (error) {
        events.send(('error', _errorText(error)));
      }
    }
  } catch (error) {
    events.send(('error', _errorText(error)));
  } finally {
    vm?.close();
    commands.close();
  }
}

Future<Object?> _execute(LuaVm vm, String command, Object? data) async {
  Object? invoke(String entry, List<Object?> args) =>
      vm.call('translator', entry, args, (vm, index) => vm.read(index));

  switch (command) {
    case 'detect':
      final path = data as String;
      return invoke('detect', [path, await readScript(File(path))]);
    case 'start':
      final config = data as Map<String, Object?>;
      final source = File(config['source'] as String);
      final suffix = invoke('sidecar', [config['feature']]) as String?;
      final sidecar = suffix == null ? null : await findSidecar(source, suffix);
      return invoke('start', [
        config,
        await readScript(source),
        if (sidecar != null) await readScript(sidecar),
      ]);
    case 'step':
      return invoke('step', [data]);
    case 'apply':
      return invoke('apply', [data]);
    case 'encode':
      return vm.call('translator', 'encode', [data], (vm, index) {
        final main = vm.optionalBytes(index);
        if (main == null) {
          throw LuaException(vm.optionalBytes(index + 1) == null
              ? 'The codec returned no encoded data'
              : vm.string(index + 1));
        }
        final sidecar = vm.optionalBytes(index + 1);
        return (
          TransferableTypedData.fromList([main]),
          sidecar == null ? null : TransferableTypedData.fromList([sidecar]),
          sidecar == null ? null : vm.string(index + 2),
        );
      }, results: 3);
    default:
      throw const LuaException('Unknown translation worker operation');
  }
}

String _errorText(Object error) => error is FileSystemException
    ? '${error.message}: ${error.path ?? ''}'
    : error.toString();
