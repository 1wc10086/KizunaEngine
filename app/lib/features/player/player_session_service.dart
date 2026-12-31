import 'dart:typed_data';

import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/bridge/engine_bridge.dart';
import '../../core/bridge/protocol_consts.dart';
import 'player_notifier.dart' show playerSessionProvider;

/// 播放页 → 引擎会话的**只读操作 seam**。
///
/// 播放页（View）原本直接 `ref.read(playerSessionProvider)` 拿到 `EngineBridge`
/// 并调用 `audioDone` / `setOption` / `slots`，等于让页面层同时知道
/// “会话在哪个 provider 里、协议常量叫什么、RPC 长什么样”。这里只把
/// 页面确实用到的那几个调用收口成方法，页面不再接触 `EngineBridge`、
/// `KzOption` 与协议类型。
///
/// 刻意保持极薄、无状态、无缓存：
///  - 不持有自己的 bridge 生命周期（bridge 仍由 `PlayerNotifier` 创建/销毁），
///    这里只转发，避免出现第二个所有者；
///  - 不包装逐帧通道（compose/drawList/bakeTexture 仍走 notifier），
///    以免把热路径再串一层 Future；
///  - 读写存档、输入、播片完成等会改变游戏状态的调用仍归 ViewModel
///    （`PlayerNotifier`），Service 只承担“页面需要的一次性查询/设置”。
class PlayerSessionService {
  PlayerSessionService(this._bridge);

  final EngineBridge _bridge;

  /// Pulls a bounded PCM chunk from the current Go engine.
  Future<Uint8List> readPcm(String path, int bytes) async {
    final output = Uint8List(bytes);
    final count = await _bridge.readAsset(path, output);
    return Uint8List.sublistView(output, 0, count.clamp(0, bytes).toInt());
  }

  /// 宿主侧音频播放完成回执（voice/SE 播完后允许脚本继续）。
  Future<bool> audioDone({
    required String file,
    required bool voice,
    required int channel,
    int serial = 0,
  }) =>
      _bridge.audioDone(file: file, voice: voice, channel: channel, serial: serial);

  /// 把宿主设置里的“显示消息框”开关推给引擎（进游戏时一次、改设置时一次）。
  Future<bool> setShowMessageFrame(bool value) {
    // classic 的 SetOption(0) 是“隐藏消息窗口并暂停逐字”，不是宿主的“显示消息框”
    // 外观开关；classic 恒自绘消息窗，不能把这个设置推过去（否则进游戏或切设置会
    // 意外藏掉对话框或把玩家手动隐藏的窗口强行拉出）。
    if (_bridge.isKaguyaClassic) {
      return Future<bool>.value(false);
    }
    return _bridge.setOption(KzOption.showMessageFrame, value);
  }

  /// 宿主兜底存档面板的槽位列表（仅在引擎不自绘存读档界面时使用）。
  Future<List<EngineSlot>> slots() => _bridge.slots();

  /// One slot's thumbnail preview (raw RGBA pixels + dimensions); used by
  /// the host save/load panel when the engine provides previews.
  Future<SlotPreview> slotPreview(int slot) => _bridge.slotPreview(slot);
}

/// 会话为空时返回 null：页面在 `start()` 完成前就会读它，必须允许缺席。
///
/// 用 `Provider` 派生而不是让页面 `watch` 原始 bridge：
/// 只在 bridge 实例变化时产生新值，`ref.listen` 的 identity 判断保持正确，
/// 不会因为无关状态变化反复触发。
final playerSessionServiceProvider =
    Provider<PlayerSessionService?>((ref) {
  final bridge = ref.watch(playerSessionProvider);
  return bridge == null ? null : PlayerSessionService(bridge);
});
