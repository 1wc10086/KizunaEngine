import 'dart:async';
import 'dart:io';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:path/path.dart' as p;

import 'settings_models.dart';
import 'settings_store.dart';
import 'translator_settings.dart';
import 'usage_stats.dart';
import 'yuris_launch_settings.dart';

export 'settings_models.dart';
export 'translator_settings.dart';
export 'yuris_launch_settings.dart';

/// 仓库注入点，由组合根（main.dart）用 `overrideWithValue` 提供。
///
/// 放在 core 而不是某个 feature 的 viewmodel 里：设置仓库是"模型层"的一环，
/// 播放页、翻译页、关于页都要读它，让 feature 之间互相 import viewmodel
/// 只会制造横向依赖。默认实现故意抛错——漏注入应该在启动期就炸，
/// 而不是静默落到空目录、让用户以为设置被清空。
final settingsRepositoryProvider = Provider<SettingsRepository>((ref) {
  throw UnimplementedError('settingsRepositoryProvider is not overridden');
});

class SettingsRepository {
  SettingsRepository._(this._directory);

  /// 惰性打开：构造本身不碰文件系统——支持目录解析是平台调用、mkdir 是文件 I/O，
  /// 都不该挡首帧。读写的实现本来就是 async，首次访问时再 await 打开结果即可，
  /// 语义与原先的 open() 一致（目录先建好；文件不存在就是默认值）。
  factory SettingsRepository.lazy(Future<String> Function() directory) =>
      SettingsRepository._(directory);

  final Future<String> Function() _directory;
  final Map<String, Future<JsonFileStore>> _stores =
      <String, Future<JsonFileStore>>{};

  Future<JsonFileStore> _store(String name) {
    final cached = _stores[name];
    if (cached != null) {
      return cached;
    }
    final opened = _open(name);
    _stores[name] = opened;
    // 打开失败不保留失败态：下一次读写重试（否则一次目录错误会让设置永久不可用）。
    // 这里只是补一个错误处理，真正 await 的调用方照样能拿到同一个错误。
    unawaited(opened.then<void>((_) {}, onError: (Object error) {
      _stores.remove(name);
    }));
    return opened;
  }

  Future<JsonFileStore> _open(String name) async {
    final directory = await _directory();
    await Directory(directory).create(recursive: true);
    return JsonFileStore(File(p.join(directory, name)));
  }

  Future<AppSettings> loadAppSettings() async {
    final data = await (await _store('settings.json')).read();
    if (data == null) {
      return const AppSettings();
    }
    return AppSettings.fromJson(data);
  }

  Future<void> saveAppSettings(AppSettings settings) async {
    final store = await _store('settings.json');
    await store.write(settings.toJson());
  }

  Future<TranslatorSettings> loadTranslatorSettings() async {
    final data = await (await _store('translator.json')).read();
    if (data == null) {
      return const TranslatorSettings();
    }
    return TranslatorSettings.fromJson(data);
  }

  Future<void> saveTranslatorSettings(TranslatorSettings settings) async {
    final store = await _store('translator.json');
    await store.write(settings.toJson());
  }

  /// YU-RIS 单游戏启动配置。
  ///
  /// 单独一个文件而不是塞进 settings.json：这份表按游戏目录增长，和
  /// "全局设置"的生命周期不同（删游戏/清库时它可以整份重置），也不会
  /// 让每次改主题都重写一份可能很长的目录表。
  Future<YurisLaunchStore> loadYurisLaunchStore() async {
    final data = await (await _store('yuris_launch.json')).read();
    if (data == null) {
      return const YurisLaunchStore();
    }
    return YurisLaunchStore.fromJson(data);
  }

  Future<void> saveYurisLaunchStore(YurisLaunchStore store) async {
    final file = await _store('yuris_launch.json');
    await file.write(store.toJson());
  }

  /// 本地使用统计。与设置分开一个文件，理由见 UsageStats 的类注释。
  Future<UsageStats> loadUsageStats() async {
    final data = await (await _store('usage_stats.json')).read();
    if (data == null) {
      return const UsageStats();
    }
    return UsageStats.fromJson(data);
  }

  Future<void> saveUsageStats(UsageStats stats) async {
    final store = await _store('usage_stats.json');
    await store.write(stats.toJson());
  }

  Future<void> close() => Future<void>.value();
}
