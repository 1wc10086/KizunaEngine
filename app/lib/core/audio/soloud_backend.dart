// flutter_soloud backend.
//
// SoLoud (via miniaudio) is the default decoder: it mixes many voices natively,
// has low start latency, and is available on all five shipping platforms. What it
// does *not* do is decode everything a Kiseki-era krkr title ships — TwinVQ (.vqf)
// and a few MPEG audio variants are the usual suspects — so a failed load here is
// expected and must stay cheap: the orchestrator falls through to the fvp backend
// on the same request.
import 'dart:async';

import 'package:flutter_soloud/flutter_soloud.dart';

import 'audio_backend.dart';

/// Voice backed by one SoLoud `play()` handle.
///
/// The handle is what makes a voice observable: SoLoud has no "did this specific
/// instance finish" callback for the way games use it, so a periodic poll reads
/// [SoLoud.getIsValidVoiceHandle]. That is the same mechanism the original engine
/// uses (it polls its own buffer state), and it keeps completion tied to the
/// decoder rather than to a wall-clock estimate.
final class _SoloudVoice implements AudioVoice {
  _SoloudVoice({
    required this.path,
    required this.source,
    required this.handle,
    required this.loop,
    required this.volume,
    required this.paused,
  });

  @override
  final String path;

  final AudioSource source;
  SoundHandle? handle;

  @override
  bool loop;

  @override
  double volume;

  @override
  bool paused;

  @override
  bool disposed = false;

  Timer? pcmTimer;
  bool pcmStream = false;
  bool pcmFilling = false;
}

class SoloudBackend
    implements AudioBackend, AudioPositionBackend, AudioSeekBackend, AudioTimelineBackend, AudioLoopBackend, AudioPanBackend, EnginePcmBackend {
  SoloudBackend({
    this.maxCachedSources = 24,
  });

  /// How many decoded sources stay resident.
  ///
  /// A voice's source must stay alive while it plays, but a session touches
  /// hundreds of samples: every voice line is a file of its own, and decoded PCM
  /// is 1–2MB per line. Unbounded caching is the fastest way to an OOM kill on a
  /// phone, so the least recently used *idle* entries are evicted.
  final int maxCachedSources;

  final Map<String, AudioSource> _sources = <String, AudioSource>{};
  final List<String> _order = <String>[];
  final Map<String, int> _active = <String, int>{};

  final Set<_SoloudVoice> _pcmVoices = {};

  bool _ready = false;
  bool _closed = false;

  @override
  String get name => 'soloud';

  @override
  bool get ready => _ready;

  @override
  Future<void> init() async {
    if (_ready || _closed) {
      return;
    }
    try {
      await SoLoud.instance.init();
      // SoLoud defaults to 16 concurrent voices and silently drops the oldest
      // beyond that. A KAG scene can exceed it (BGM + voice + several SE), and the
      // dropped one would be the voice line the player is reading, so raise the
      // cap; the engine's per-channel identity means nothing legitimately needs
      // hundreds.
      try {
        SoLoud.instance.setMaxActiveVoiceCount(64);
      } catch (_) {}
      _ready = true;
    } catch (_) {
      // A device that refuses to open (no audio route, emulator without audio)
      // must not take the game down; the fvp backend still works.
      _ready = false;
    }
  }

  @override
  Future<void> deinit() async {
    if (_closed) {
      return;
    }
    _closed = true;
    _ready = false;
    await disposeAll();
    try {
      SoLoud.instance.deinit();
    } catch (_) {}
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
    if (!_ready || _closed) {
      return null;
    }
    final source = await _load(path, stream: stream);
    if (source == null || _closed) {
      return null;
    }
    SoundHandle? handle;
    try {
      final seek = startAt > Duration.zero;
      // Seek before unpausing so the decoder never plays the file header or
      // an earlier syllable while the script is starting at an offset.
      handle = SoLoud.instance.play(
        source,
        volume: _clamp(volume),
        looping: loop,
        paused: paused || seek,
      );
      // SoLoud returns a handle even when it dropped the voice (voice cap).
      // Treating that as success would make the orchestrator believe the sample
      // is playing, so verify it before committing.
      if (!SoLoud.instance.getIsValidVoiceHandle(handle)) {
        return null;
      }
      if (seek) {
        SoLoud.instance.seek(handle, startAt);
        if (!paused) {
          SoLoud.instance.setPause(handle, false);
        }
      }
      _active[path] = (_active[path] ?? 0) + 1;
      return _SoloudVoice(
        path: path,
        source: source,
        handle: handle,
        loop: loop,
        volume: _clamp(volume),
        paused: paused,
      );
    } catch (_) {
      if (handle != null) {
        try {
          await SoLoud.instance.stop(handle);
        } catch (_) {}
      }
      return null;
    }
  }

  @override
  void setPan(AudioVoice voice, double pan) {
    if (voice is! _SoloudVoice || voice.disposed || voice.handle == null) {
      return;
    }
    try {
      SoLoud.instance.setPan(voice.handle!, pan);
    } catch (_) {
      // A short sample can finish before the queued pan update arrives.
    }
  }

  @override
  bool configureTimeline(
    AudioVoice voice, {
    required double rate,
    required Duration startAt,
    required Duration loopStart,
    required Duration loopEnd,
  }) {
    if (voice is! _SoloudVoice || voice.disposed || voice.handle == null) {
      return false;
    }
    final handle = voice.handle!;
    try {
      if (rate != 1.0) {
        SoLoud.instance.setRelativePlaySpeed(handle, rate);
      }
      if (voice.loop && loopEnd > loopStart) {
        SoLoud.instance.setLoopPoint(handle, loopStart);
        SoLoud.instance.setLoopEndPoint(handle, loopEnd);
        return true;
      }
    } catch (_) {
      // The voice can disappear if the device changed while opening it.
    }
    return false;
  }

  @override
  Future<AudioVoice?> startPcm(
    String path, {
    required double volume,
    required bool paused,
    required EnginePcmReader reader,
  }) async {
    if (!_ready || _closed) {
      return null;
    }
    AudioSource? source;
    try {
      source = SoLoud.instance.setBufferStream(
        bufferingType: BufferingType.released,
        bufferingTimeNeeds: 0.12,
        sampleRate: 44100,
        channels: Channels.stereo,
        format: BufferType.s16le,
        maxBufferSizeDuration: const Duration(seconds: 2),
      );
      // Prebuffer 200 ms to tolerate a slow bridge frame. A released stream
      // discards played data and is refilled only below the target level.
      final initial = await reader(path, 44100 * 4 ~/ 5);
      if (initial.isEmpty || _closed) {
        await SoLoud.instance.disposeSource(source);
        return null;
      }
      SoLoud.instance.addAudioDataStream(source, initial);
      final handle = SoLoud.instance.play(
        source,
        volume: _clamp(volume),
        paused: paused,
      );
      final voice = _SoloudVoice(
        path: path,
        source: source,
        handle: handle,
        loop: true,
        volume: _clamp(volume),
        paused: paused,
      )..pcmStream = true;
      _pcmVoices.add(voice);
      voice.pcmTimer = Timer.periodic(const Duration(milliseconds: 50), (_) {
        unawaited(_refillPcm(voice, reader));
      });
      return voice;
    } catch (_) {
      if (source != null) {
        try {
          await SoLoud.instance.disposeSource(source);
        } catch (_) {}
      }
      return null;
    }
  }

  Future<void> _refillPcm(_SoloudVoice voice, EnginePcmReader reader) async {
    if (voice.disposed || voice.paused || voice.pcmFilling || _closed) {
      return;
    }
    voice.pcmFilling = true;
    try {
      // SoLoud stores float32 stereo internally (8 bytes per frame).
      final buffered = SoLoud.instance.getBufferSize(voice.source);
      final missing = 44100 ~/ 4 - buffered ~/ 8;
      if (missing <= 0) {
        return;
      }
      final data = await reader(voice.path, missing * 4);
      if (voice.disposed || _closed) {
        return;
      }
      if (data.isEmpty) {
        voice.pcmTimer?.cancel();
        SoLoud.instance.setDataIsEnded(voice.source);
      } else {
        SoLoud.instance.addAudioDataStream(voice.source, data);
      }
    } catch (_) {
      voice.pcmTimer?.cancel();
    } finally {
      voice.pcmFilling = false;
    }
  }

  @override
  Future<void> stop(AudioVoice voice) async {
    if (voice is! _SoloudVoice || voice.disposed) {
      return;
    }
    voice.disposed = true;
    voice.pcmTimer?.cancel();
    if (voice.pcmStream) {
      _pcmVoices.remove(voice);
      final handle = voice.handle;
      voice.handle = null;
      try {
        if (handle != null) {
          await SoLoud.instance.stop(handle);
        }
        await SoLoud.instance.disposeSource(voice.source);
      } catch (_) {}
      return;
    }
    final handle = voice.handle;
    voice.handle = null;
    final count = (_active[voice.path] ?? 1) - 1;
    if (count > 0) {
      _active[voice.path] = count;
    } else {
      _active.remove(voice.path);
    }
    if (handle == null) {
      return;
    }
    try {
      await SoLoud.instance.stop(handle);
    } catch (_) {}
  }

  @override
  void setVolume(AudioVoice voice, double volume) {
    if (voice is! _SoloudVoice || voice.disposed) {
      return;
    }
    voice.volume = _clamp(volume);
    final handle = voice.handle;
    if (handle == null) {
      return;
    }
    try {
      SoLoud.instance.setVolume(handle, voice.volume);
    } catch (_) {}
  }

  @override
  void setLooping(AudioVoice voice, bool loop, Duration start, Duration end) {
    if (voice is! _SoloudVoice || voice.disposed || voice.handle == null) return;
    try {
      final handle = voice.handle!;
      SoLoud.instance.setLoopPoint(handle, start);
      SoLoud.instance.setLoopEndPoint(handle, end > start ? end : null);
      SoLoud.instance.setLooping(handle, loop);
      voice.loop = loop;
    } catch (_) {}
  }

  @override
  void setPaused(AudioVoice voice, bool paused) {
    if (voice is! _SoloudVoice || voice.disposed) {
      return;
    }
    voice.paused = paused;
    final handle = voice.handle;
    if (handle == null) {
      return;
    }
    try {
      SoLoud.instance.setPause(handle, paused);
    } catch (_) {}
  }

  @override
  Duration? position(AudioVoice voice) {
    if (voice is! _SoloudVoice || voice.disposed) {
      return null;
    }
    final handle = voice.handle;
    if (handle == null) {
      return null;
    }
    try {
      if (SoLoud.instance.getIsValidVoiceHandle(handle)) {
        return SoLoud.instance.getPosition(handle);
      }
    } catch (_) {}
    return null;
  }

  /// Seek to [position] (same call [start] uses for its startAt offset).
  /// Used by the orchestrator to emulate loop regions: when the playhead
  /// passes the loop end it seeks back to the loop start.
  @override
  void seekTo(AudioVoice voice, Duration position) {
    if (voice is! _SoloudVoice || voice.disposed) {
      return;
    }
    final handle = voice.handle;
    if (handle == null) {
      return;
    }
    try {
      SoLoud.instance.seek(handle, position);
    } catch (_) {}
  }

  @override
  Future<bool> finished(AudioVoice voice) async {
    if (voice is! _SoloudVoice) {
      return true;
    }
    // A looping voice never completes, even if the decoder stopped: KAG expects the
    // buffer to keep its slot until the script stops it.
    if (voice.loop) {
      return false;
    }
    if (voice.disposed) {
      return true;
    }
    final handle = voice.handle;
    if (handle == null) {
      return true;
    }
    if (voice.paused) {
      return false;
    }
    try {
      return !SoLoud.instance.getIsValidVoiceHandle(handle);
    } catch (_) {
      return true;
    }
  }

  @override
  Future<void> disposeAll() async {
    for (final voice in _pcmVoices.toList()) {
      await stop(voice);
    }
    for (final source in _sources.values) {
      try {
        await SoLoud.instance.disposeSource(source);
      } catch (_) {}
    }
    _sources.clear();
    _order.clear();
    _active.clear();
  }

  Future<AudioSource?> _load(String path, {required bool stream}) async {
    final cached = _sources[path];
    if (cached != null) {
      _touch(path);
      return cached;
    }
    try {
      final source = await SoLoud.instance
          .loadFile(path, mode: stream ? LoadMode.disk : LoadMode.memory);
      if (_closed) {
        try {
          await SoLoud.instance.disposeSource(source);
        } catch (_) {}
        return null;
      }
      _sources[path] = source;
      _order.add(path);
      _evict();
      return source;
    } catch (_) {
      // Disk mode can fail where memory mode succeeds (files inside an archive
      // copy that the engine rewrote under us, incomplete writes). Retry once in
      // memory before declaring the format unsupported, so a BGM does not drop a
      // whole step down to the fallback backend for a transient reason.
      if (!stream) {
        return null;
      }
      return _load(path, stream: false);
    }
  }

  void _touch(String path) {
    _order.remove(path);
    _order.add(path);
  }

  bool _inUse(String path) => (_active[path] ?? 0) > 0;

  /// Evicts idle sources in LRU order. Never evicts a source a live voice is
  /// playing — `disposeSource` stops every handle of that source, which would cut
  /// a BGM off mid-phrase.
  void _evict() {
    final overflow = _order.length - maxCachedSources;
    if (overflow <= 0) {
      return;
    }
    for (final path in _order.sublist(0, overflow)) {
      if (_inUse(path)) {
        continue;
      }
      _order.remove(path);
      final source = _sources.remove(path);
      if (source != null) {
        try {
          SoLoud.instance.disposeSource(source);
        } catch (_) {}
      }
    }
  }

  static double _clamp(double value) {
    if (!value.isFinite) {
      return 0;
    }
    return value.clamp(0, 1).toDouble();
  }
}
