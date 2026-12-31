import 'dart:io';

import 'package:flutter/services.dart';

/// 桌面快捷方式的 Dart 侧入口（Android 由 MainActivity 的
/// HomeShortcutChannel 实现；其他平台没有该通道，一律降级为"不支持"）。
///
/// 冷启动与热启动两条回路：
///  * 冷启动：用户点桌面图标时应用没在跑，目录放在启动 Intent 里，
///    Dart 在首帧后调 [takePendingDir] 取走并进播放页；
///  * 热启动：应用已在跑时同一 Intent 走 onNewIntent，
///    原生通过本通道的 openGame 方法调用通知 Dart（见 [setOpenGameHandler]）。
/// 两条路都只递一个游戏目录字符串，路由跳转仍归 Dart 层（与 go_router 一致）。
class HomeShortcutService {
  HomeShortcutService();

  static const MethodChannel _channel = MethodChannel('kizuna/shortcut');

  /// 在主屏幕创建指向某部游戏的快捷方式。返回 false 表示当前桌面
  /// 启动器不支持固定快捷方式（Android 26+ 的 requestPinShortcut 无效）
  /// 或平台没有实现——调用方据此提示用户，而不是假装已创建。
  Future<bool> createGameShortcut({
    required String name,
    required String dir,
    String? iconPath,
  }) async {
    if (!Platform.isAndroid) {
      return false;
    }
    try {
      final ok = await _channel.invokeMethod<bool>('create', <String, Object?>{
        'name': name,
        'dir': dir,
        'iconPath': iconPath,
      });
      return ok ?? false;
    } catch (_) {
      return false;
    }
  }

  /// 取走冷启动时可能携带的游戏目录（取走即清空，避免每次回前台重复打开）。
  Future<String?> takePendingDir() async {
    if (!Platform.isAndroid) {
      return null;
    }
    try {
      final dir = await _channel.invokeMethod<String>('takePendingDir');
      return (dir == null || dir.isEmpty) ? null : dir;
    } catch (_) {
      return null;
    }
  }

  /// 注册热启动回调：应用运行中点桌面图标时由原生侧推目录过来。
  void setOpenGameHandler(Future<void> Function(String dir)? handler) {
    _channel.setMethodCallHandler((call) async {
      if (call.method == 'openGame' && handler != null) {
        final dir = call.arguments as String?;
        if (dir != null && dir.isNotEmpty) {
          await handler(dir);
        }
      }
    });
  }
}
