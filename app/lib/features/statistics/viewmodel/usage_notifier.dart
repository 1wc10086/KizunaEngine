import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../../core/settings/settings.dart';
import '../../../core/settings/usage_stats.dart';

/// 使用统计的状态持有者：读一次盘，之后每次"记一笔"都串行落盘。
///
/// 写入串行化照抄 SettingsNotifier 的办法（_pendingWrite 链）：启动记
/// 应用程序打开、进游戏记游戏打开可能在同一时刻到达，两个异步写若并发
/// 读-改-写同一份 JSON，后完成的会把先完成的覆盖掉。各记一笔的开销只有
/// 一次小 JSON 写，不值得为它再造一套锁。
class UsageNotifier extends AsyncNotifier<UsageStats> {
  SettingsRepository get _repo => ref.read(settingsRepositoryProvider);

  @override
  Future<UsageStats> build() async {
    final repo = _repo;
    return repo.loadUsageStats();
  }

  Future<void> _pendingWrite = Future<void>.value();

  Future<void> _update(UsageStats Function(UsageStats current) change) {
    final operation = _pendingWrite.then((_) async {
      final updated = change(state.asData?.value ?? await future);
      await _repo.saveUsageStats(updated);
      state = AsyncData(updated);
    });
    _pendingWrite = operation.then<void>((_) {},
        onError: (Object _, StackTrace __) {});
    return operation;
  }

  /// 进程启动时记一次（main.dart 首帧后调用，每次冷启动恰一次）。
  Future<void> recordAppOpen() =>
      _update((current) => current.recordAppOpen(DateTime.now()));

  /// 打开一部游戏时记一次：次数 +1、刷新最近列表与最后打开时间。
  ///
  /// 参数用原始字段而不是 ScanEntry：深链接/桌面快捷方式冷启动时播放页
  /// 没有库条目（entry 为 null），字段只能靠目录拼出来；让调用方（播放页）
  /// 在入口处收拢两种来路，本层只认字段，不关心条目从哪来。
  Future<void> recordGameOpen({
    required String directory,
    required String name,
    String coverPath = '',
    String brandId = '',
    String brandName = '',
    List<String> extraDirs = const <String>[],
  }) {
    return _update(
      (current) => current.recordGameOpen(
        directory: directory,
        name: name,
        coverPath: coverPath,
        brandId: brandId,
        brandName: brandName,
        extraDirs: extraDirs,
        now: DateTime.now(),
      ),
    );
  }
}

final usageStatsProvider =
    AsyncNotifierProvider<UsageNotifier, UsageStats>(UsageNotifier.new);
