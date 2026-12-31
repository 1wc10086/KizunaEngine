import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/bridge/engine_bridge.dart';

/// Chooses the native provider and opens its transport. The C++ engine's
/// current font hook is process-global, so overlapping KRKR workers must be
/// retired in sequence before a new isolate registers a callback.
class NativeEngineService {
  static const engineKrEnabled =
      bool.fromEnvironment('KIZUNA_ENGINEKR', defaultValue: true);

  EngineBridge? _lastKrkr;
  Future<void> _krkrQueue = Future<void>.value();

  Future<EngineBridge> openLibrary() =>
      EngineBridge.spawn(composeWorker: false);

  Future<EngineBridge> openPlayback(String brandId) {
    if (!brandId.startsWith('krkr')) {
      return EngineBridge.spawn(nativeLibrary: 'enginego');
    }

    if (!engineKrEnabled) {
      return Future.error(UnsupportedError('KiriKiri runtime is unavailable'));
    }

    final next = _krkrQueue.then((_) async {
      await _lastKrkr?.dispose();
      final bridge = await EngineBridge.spawn(
        nativeLibrary: 'enginekr',
        composeWorker: false,
      );
      _lastKrkr = bridge;
      return bridge;
    });
    // A failed launch must not prevent the next game from starting.
    _krkrQueue = next.then<void>((_) {}, onError: (Object _, StackTrace __) {});
    return next;
  }
}

final nativeEngineServiceProvider = Provider<NativeEngineService>(
  (ref) => NativeEngineService(),
);
