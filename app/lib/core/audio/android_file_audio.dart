import 'dart:async';

import 'package:flutter/services.dart';

import 'audio_backend.dart';

final class _AndroidVoice implements AudioVoice {
  _AndroidVoice(this.id, this.path, this.loop, this.volume, this.paused);

  final int id;
  @override
  final String path;
  @override
  bool loop;
  @override
  double volume;
  @override
  bool paused;
  @override
  bool disposed = false;
  Duration? position;
}

/// Streams regular files through Android's media service. The engine and
/// mixer still own channel identity, cue order, gain ramps and wait semantics.
final class AndroidFileAudioBackend
    implements AudioBackend, AudioPositionBackend, AudioTimelineBackend,
        AudioLoopBackend, AudioPanBackend {
  static const _channel = MethodChannel('kizuna/file_audio');
  final _voices = <_AndroidVoice>{};
  bool _ready = false;

  @override
  String get name => 'android-file';

  @override
  bool get ready => _ready;

  @override
  Future<void> init() async {
    try {
      _ready = await _channel.invokeMethod<bool>('ready') == true;
    } on PlatformException {
      _ready = false;
    } on MissingPluginException {
      _ready = false;
    }
  }

  @override
  Future<AudioVoice?> start(
    String path, {
    required double volume,
    required bool loop,
    required bool stream,
    required bool paused,
    Duration startAt = Duration.zero,
  }) async {
    final id = await _channel.invokeMethod<int>('start', {
      'path': path,
      'volume': volume,
      'loop': loop,
      'paused': paused,
      'startMs': startAt.inMilliseconds,
    });
    if (id == null) return null;
    final voice = _AndroidVoice(id, path, loop, volume, paused);
    _voices.add(voice);
    return voice;
  }

  @override
  Future<void> stop(AudioVoice voice) async {
    if (voice is! _AndroidVoice || voice.disposed) return;
    voice.disposed = true;
    _voices.remove(voice);
    await _invoke<void>('stop', voice);
  }

  @override
  Future<void> deinit() async {
    _ready = false;
    await disposeAll();
  }

  @override
  Future<void> disposeAll() async {
    for (final voice in _voices.toList()) {
      await stop(voice);
    }
  }

  @override
  void setPaused(AudioVoice voice, bool paused) {
    if (voice is! _AndroidVoice || voice.disposed) return;
    voice.paused = paused;
    unawaited(_invoke<void>('pause', voice, {'paused': paused}));
  }

  @override
  void setVolume(AudioVoice voice, double volume) {
    if (voice is! _AndroidVoice || voice.disposed) return;
    voice.volume = volume;
    unawaited(_invoke<void>('volume', voice, {'volume': volume}));
  }

  @override
  void setPan(AudioVoice voice, double pan) {
    if (voice is! _AndroidVoice || voice.disposed) return;
    unawaited(_invoke<void>('pan', voice, {'pan': pan}));
  }

  @override
  Future<bool> finished(AudioVoice voice) async {
    if (voice is! _AndroidVoice || voice.disposed) return true;
    final position = await _invoke<int>('position', voice);
    if (position == null) return true;
    voice.position = Duration(milliseconds: position);
    return false;
  }

  @override
  Duration? position(AudioVoice voice) =>
      voice is _AndroidVoice ? voice.position : null;

  @override
  bool configureTimeline(
    AudioVoice voice, {
    required double rate,
    required Duration startAt,
    required Duration loopStart,
    required Duration loopEnd,
  }) {
    if (voice is! _AndroidVoice || voice.disposed || loopEnd <= loopStart) {
      return false;
    }
    unawaited(_invoke<void>('timeline', voice, {
      'loopStartMs': loopStart.inMilliseconds,
      'loopEndMs': loopEnd.inMilliseconds,
    }));
    return true;
  }

  @override
  void setLooping(AudioVoice voice, bool loop, Duration start, Duration end) {
    if (voice is! _AndroidVoice || voice.disposed) return;
    voice.loop = loop;
    unawaited(_invoke<void>('loop', voice, {
      'loop': loop,
      'loopStartMs': start.inMilliseconds,
      'loopEndMs': end.inMilliseconds,
    }));
  }

  Future<T?> _invoke<T>(
    String method,
    _AndroidVoice voice, [
    Map<String, Object> args = const {},
  ]) async {
    try {
      return await _channel.invokeMethod<T>(method, {'id': voice.id, ...args});
    } on PlatformException {
      return null;
    } on MissingPluginException {
      return null;
    }
  }
}
