import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../../core/platform/home_shortcut.dart';

/// 创建桌面快捷方式的忙碌态 + 平台服务转发。
///
/// 状态只有一个 bool（是否正在请求系统创建）：弹窗按钮据此禁用防连点。
/// 真正的系统交互（固定快捷方式、图标解码、启动器兼容性判断）都在
/// 原生侧，这里只负责把参数收拢后一次递过去，结果原样回给视图提示。
class ShortcutNotifier extends Notifier<bool> {
  HomeShortcutService get _service =>
      ref.read(homeShortcutServiceProvider);

  @override
  bool build() => false;

  /// [iconPath] 为空时原生侧回退到游戏封面或应用图标（弹窗层已按
  /// 选图 → 封面 → 无图标的顺序选好，这里不做二次兜底决策）。
  Future<bool> create({
    required String name,
    required String dir,
    String? iconPath,
  }) async {
    if (state) {
      return false;
    }
    state = true;
    try {
      return await _service.createGameShortcut(
        name: name,
        dir: dir,
        iconPath: (iconPath == null || iconPath.isEmpty) ? null : iconPath,
      );
    } finally {
      state = false;
    }
  }
}

final shortcutProvider = NotifierProvider<ShortcutNotifier, bool>(
  ShortcutNotifier.new,
);

final homeShortcutServiceProvider = Provider<HomeShortcutService>(
  (ref) => HomeShortcutService(),
);
