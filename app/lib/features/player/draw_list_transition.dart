import 'dart:ui' as ui;

/// The program can be shared, but the shader and its bound images belong to one
/// playback session. A pending or failed load must not advertise psC support.
class KzTransitionShader {
  static Future<ui.FragmentProgram>? _program;
  ui.FragmentShader? _shader;
  Future<void>? _pending;
  bool _disposed = false;

  ui.FragmentShader? get ready => _shader;

  Future<void> preload() => _disposed ? Future<void>.value() : (_pending ??= _load());

  Future<void> _load() async {
    try {
      final program = await (_program ??=
          ui.FragmentProgram.fromAsset('shaders/engine_transition.frag'));
      if (!_disposed) {
        _shader = program.fragmentShader();
      }
    } catch (_) {
      // The native renderer still composes exact bitmap frames on hosts that
      // cannot load a runtime fragment program.
    }
  }

  void dispose() {
    _disposed = true;
    _shader?.dispose();
    _shader = null;
  }
}
