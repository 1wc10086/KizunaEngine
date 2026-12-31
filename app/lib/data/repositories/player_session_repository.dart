import '../../core/bridge/engine_bridge.dart';
import '../services/native_engine_service.dart';

/// Owns the bridge for one player lifecycle. Opening can outlive the view
/// that requested it, so a generation check retires a late result.
class PlayerSessionRepository {
  PlayerSessionRepository(this._service);

  final NativeEngineService _service;
  EngineBridge? _bridge;
  int _generation = 0;
  bool _closed = false;

  EngineBridge? get bridge => _bridge;

  Future<EngineBridge?> open(String brandId) async {
    if (_closed) return null;
    final generation = ++_generation;
    final previous = _bridge;
    _bridge = null;
    await previous?.dispose();

    if (_closed || generation != _generation) return null;
    final bridge = await _service.openPlayback(brandId);
    if (_closed || generation != _generation) {
      await bridge.dispose();
      return null;
    }
    _bridge = bridge;
    return bridge;
  }

  Future<void> close() async {
    _closed = true;
    _generation++;
    final bridge = _bridge;
    _bridge = null;
    await bridge?.dispose();
  }
}
