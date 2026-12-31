import 'dart:io';

import 'package:flutter/services.dart';

typedef KrkrTexture = ({int token, int id});

/// Owns a single Flutter texture backed by an Android SurfaceProducer.
class KrkrTextureService {
  static const _channel = MethodChannel('kizuna/krkr_texture');

  KrkrTexture? _texture;
  int _width = 0;
  int _height = 0;
  bool _closed = false;
  bool _disabled = false;

  Future<KrkrTexture?> configure(int width, int height) async {
    if (!Platform.isAndroid || _closed || _disabled ||
        width <= 0 || height <= 0 || width * height > 3840 * 2160) {
      return null;
    }
    if (_texture != null && _width == width && _height == height) {
      return _texture;
    }
    try {
      final result = await _channel.invokeMapMethod<String, int>('configure', {
        'token': _texture?.token,
        'width': width,
        'height': height,
      });
      final token = result?['token'];
      final id = result?['id'];
      if (token == null || id == null) {
        await disable();
        return null;
      }
      if (_closed) {
        await _release(token);
        return null;
      }
      _width = width;
      _height = height;
      return _texture = (token: token, id: id);
    } on PlatformException {
      await disable();
      return null;
    } on MissingPluginException {
      _disabled = true;
      return null;
    }
  }

  Future<void> disable() async {
    _disabled = true;
    await close();
  }

  Future<void> close() async {
    _closed = true;
    final token = _texture?.token;
    _texture = null;
    if (token != null) await _release(token);
  }

  Future<void> _release(int token) async {
    try {
      await _channel.invokeMethod<void>('release', {'token': token});
    } on PlatformException {
      // Activity teardown also releases its registered texture producers.
    } on MissingPluginException {
      // The Flutter engine already detached its platform channels.
    }
  }
}
