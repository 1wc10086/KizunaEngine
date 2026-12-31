import 'package:flutter/services.dart';

const MethodChannel _channel = MethodChannel('kizuna/wakelock');

/// 游玩时屏幕常亮开关。
///
/// 实现在 Android MainActivity：给窗口加/清 FLAG_KEEP_SCREEN_ON，
/// 不引入额外插件依赖（系统页面切换、息屏策略都归窗口所有，播放页进出
/// 各调一次即可）。没有原生实现的平台（桌面/iOS）会收到
/// MissingPluginException——这里吞掉：常亮只是体验优化，失败不该打断游玩。
Future<void> setPlayerKeepScreenOn(bool on) async {
  try {
    await _channel.invokeMethod<void>('setKeepScreenOn', <String, Object?>{
      'on': on,
    });
  } catch (_) {
    // 无原生实现：静默降级为普通息屏策略。
  }
}
