import 'dart:async';
import 'dart:convert';

import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../../core/bridge/engine_bridge.dart';
import '../../../core/settings/settings_snapshot.dart';
import '../../../core/settings/usage_stats.dart';
import '../../settings/viewmodel/settings_notifier.dart';
import '../../statistics/viewmodel/usage_notifier.dart';
import '../../../data/repositories/library_repository.dart';
import '../../../data/services/library_cache.dart';
import '../../../data/services/native_engine_service.dart';

/// 当前游戏根目录的只读派生值。
///
/// 以前这里是个 Notifier<String>，`build()` 里 watch 设置、`set()` 里再写回
/// 设置——两个 provider 互为源，谁先刷新取决于调用顺序，很容易出现"界面已经
/// 显示新目录、扫描还用旧值"的窗口。现在根目录只有一个来源（设置），
/// 这里只做投影，写入统一走 `SettingsNotifier.setGameRoot`。
final gameRootProvider = Provider<String>((ref) {
  final settings = ref.watch(appSettingsProvider).valueOrDefault;
  return settings.roots.firstOrNull ?? '';
});

/// 扫描用的引擎实例（Go 侧 enginego）。
///
/// 与播放页的会话分开：扫描只调 op 23，不需要 open/start，独立实例可以
/// 常驻在库页面，避免每次回到库页面都重新 spawn isolate。
final libraryEngineProvider = FutureProvider<EngineBridge>((ref) async {
  var disposed = false;
  EngineBridge? bridge;
  ref.onDispose(() {
    disposed = true;
    final current = bridge;
    if (current != null) unawaited(current.dispose());
  });
  final service = ref.watch(nativeEngineServiceProvider);
  final opened = await service.openLibrary();
  if (disposed) {
    await opened.dispose();
    throw StateError('library scan service has been disposed');
  }
  bridge = opened;
  return opened;
});

final libraryCacheProvider = Provider<LibraryCache>((ref) => LibraryCache());
final libraryRepositoryProvider = Provider<LibraryRepository>(
  (ref) => LibraryRepository(ref.watch(libraryCacheProvider)),
);

// 使用稳定的值比较：外观等无关设置变化时，不重复扫描目录。
final _rootsKeyProvider = Provider<String>((ref) => jsonEncode(
  ref.watch(appSettingsProvider).valueOrDefault.roots,
));

final _libraryCacheSnapshotProvider = FutureProvider<List<ScanEntry>?>((ref) {
  final roots = (jsonDecode(ref.watch(_rootsKeyProvider)) as List).cast<String>();
  return ref.watch(libraryRepositoryProvider).cached(roots);
});

class LibraryNotifier extends AsyncNotifier<List<ScanEntry>> {
  @override
  Future<List<ScanEntry>> build() async {
    var active = true;
    ref.onDispose(() => active = false);
    final roots = (jsonDecode(ref.watch(_rootsKeyProvider)) as List).cast<String>();
    if (roots.isEmpty) return [];
    final engine = ref.watch(libraryEngineProvider.future);
    final repository = ref.watch(libraryRepositoryProvider);
    return repository.scan(engine, roots, () => active && ref.mounted);
  }

  void rescan() => ref.invalidateSelf();
}

final libraryProvider = AsyncNotifierProvider<LibraryNotifier, List<ScanEntry>>(
  LibraryNotifier.new,
);

/// 快照和扫描是独立的异步数据源。首帧同时启动读盘与扫描，缓存可以
/// 先显示，后台扫描状态由 libraryProvider 独立提供给右上角的加载卡片。
final visibleLibraryProvider = Provider<AsyncValue<List<ScanEntry>>>((ref) {
  final fresh = ref.watch(libraryProvider);
  if (!fresh.isLoading) return fresh;
  if (fresh.isRefreshing && fresh.hasValue) return AsyncData(fresh.requireValue);
  final cached = ref.watch(_libraryCacheSnapshotProvider);
  // 根目录变化引起的重新加载不能暂时显示上一个目录的快照。
  if (!cached.isLoading && cached.value != null) {
    return AsyncData(cached.requireValue!);
  }
  return const AsyncLoading();
});

/// 库页面的搜索关键字（不落盘）。
///
/// 搜索框现在是常驻的，所以不再需要"是否展开搜索"这种状态；这里只保留
/// 关键字本身，过滤规则由 filteredLibraryProvider 负责。
class LibraryQuery {
  const LibraryQuery({this.text = ''});

  final String text;
}

/// 用 Notifier 而不是 Riverpod 3 已归入 legacy 的 StateProvider：
/// legacy 那批要从 `flutter_riverpod/legacy.dart` 单独 import，
/// 新代码没必要一开始就踩进这个坑。
class LibraryQueryNotifier extends Notifier<LibraryQuery> {
  @override
  LibraryQuery build() => const LibraryQuery();

  void setText(String value) {
    if (value == state.text) {
      return;
    }
    state = LibraryQuery(text: value);
    // 有关键字才算是"搜索输出"：清空搜索框时会立刻显示全量列表，
    // 那不是一次检索，不该闪一下加载动画。
    if (value.trim().isNotEmpty) {
      ref.read(librarySearchBusyProvider.notifier).pulse();
    }
  }

  void clear() {
    setText('');
  }
}

final libraryQueryProvider =
    NotifierProvider<LibraryQueryNotifier, LibraryQuery>(
        LibraryQueryNotifier.new);

/// 搜索结果加载指示器的忙碌状态。
///
/// 过滤本身是同步的，如果直接跟着 AsyncValue 显示指示器只会"闪一下"，
/// 比不显示更糟。需求要求搜索结果输出时至少展示 0.5s 的加载动画，
/// 所以每次输入都把状态展开成一个"至少 500ms"的窗口，计时结束自动收起。
/// 连续输入时会不断重置计时，指示器保持可见，直到最后一次输入的 500ms 之后。
class LibrarySearchBusyNotifier extends Notifier<bool> {
  static const Duration minimumVisible = Duration(milliseconds: 500);

  Timer? _timer;
  bool _disposed = false;

  @override
  bool build() {
    ref.onDispose(() {
      _disposed = true;
      _timer?.cancel();
      _timer = null;
    });
    return false;
  }

  void pulse() {
    if (_disposed) {
      return;
    }
    _timer?.cancel();
    if (!state) {
      state = true;
    }
    _timer = Timer(minimumVisible, () {
      if (_disposed) {
        return;
      }
      state = false;
    });
  }
}

final librarySearchBusyProvider =
    NotifierProvider<LibrarySearchBusyNotifier, bool>(
        LibrarySearchBusyNotifier.new);

/// 最近游玩过的游戏（最多 5 部，按最后打开时间倒序）。
///
/// 统计里存的是打开时的快照；这里与当前库条目按目录对齐：对得上的用
/// 库条目（封面/名字以扫描结果为准，启动参数也完整），对不上的用快照
/// 拼一个仅供启动的条目（品牌由播放页按目录重新探测）。
/// 排序规则在 UsageStats.recordGameOpen 落盘时完成，这里只负责取前五与对齐。
final recentGameEntriesProvider = Provider<List<ScanEntry>>((ref) {
  final stats = ref.watch(usageStatsProvider).value ?? const UsageStats();
  if (stats.recentGames.isEmpty) {
    return const <ScanEntry>[];
  }
  final library = ref.watch(visibleLibraryProvider).value ?? const <ScanEntry>[];
  final byDirectory = <String, ScanEntry>{
    for (final entry in library) entry.directory: entry,
  };
  return <ScanEntry>[
    for (final recent in stats.recentGames.take(5))
      byDirectory[recent.directory] ??
          (
            brandId: recent.brandId,
            brandName: recent.brandName,
            name: recent.name,
            directory: recent.directory,
            dataDirectory: recent.directory,
            coverPath: recent.coverPath,
            extraDirs: recent.extraDirs,
            scriptPath: '',
            hasScript: false,
          ),
  ];
});

/// 过滤后的游戏列表：把"名字/引擎名包含关键字"的规则放在 viewmodel，
/// 让 view 只负责渲染。
final filteredLibraryProvider = Provider<AsyncValue<List<ScanEntry>>>((ref) {
  final games = ref.watch(visibleLibraryProvider);
  final query = ref.watch(libraryQueryProvider.select((q) => q.text)).trim();
  if (query.isEmpty) {
    return games;
  }
  final lower = query.toLowerCase();
  return games.whenData((entries) {
    return entries.where((entry) {
      return entry.name.toLowerCase().contains(lower) ||
          entry.brandName.toLowerCase().contains(lower);
    }).toList();
  });
});
