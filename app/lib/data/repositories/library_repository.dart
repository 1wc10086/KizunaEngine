import '../../core/bridge/engine_bridge.dart';
import '../services/library_cache.dart';

/// Scans through the Go library service and publishes complete snapshots.
/// An invalidated request may finish an in-flight native scan, but must
/// never overwrite the cache for a newer root list.
class LibraryRepository {
  LibraryRepository(this._cache);

  final LibraryCache _cache;

  Future<List<ScanEntry>?> cached(List<String> roots) => _cache.read(roots);

  Future<List<ScanEntry>> scan(
    Future<EngineBridge> engine,
    List<String> roots,
    bool Function() isCurrent,
  ) async {
    final bridge = await engine;
    final entries = <String, ScanEntry>{};
    for (final root in roots) {
      if (!isCurrent()) break;
      for (final entry in await bridge.scan(root)) {
        entries[entry.directory] = entry;
      }
    }
    final games = entries.values.toList();
    if (isCurrent()) {
      await _cache.write(roots, games, isCurrent);
    }
    return games;
  }
}
