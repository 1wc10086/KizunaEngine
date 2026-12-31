import 'dart:convert';
import 'dart:io';

import '../../domain/model/scan_entry.dart';
import '../../core/platform/app_paths.dart';
import '../../core/settings/settings_store.dart';

/// 私有目录的可丢弃快照。目录列表必须完全匹配才允许首帧使用旧游戏数据。
class LibraryCache {
  Future<JsonFileStore> _store() async =>
      JsonFileStore(File('${(await appPrivateDirectory()).path}/library.json'));

  Future<List<ScanEntry>?> read(List<String> roots) async {
    try {
      final snapshot = await (await _store()).read();
      if (jsonEncode(snapshot?['roots']) != jsonEncode(roots)) return null;
      return (snapshot!['games'] as List).map((raw) {
        final item = raw as Map;
        return (
          brandId: item['brandId'] as String,
          brandName: item['brandName'] as String,
          name: item['name'] as String,
          directory: item['directory'] as String,
          dataDirectory: item['dataDirectory'] as String,
          coverPath: item['coverPath'] as String,
          extraDirs: (item['extraDirs'] as List).cast<String>(),
          scriptPath: item['scriptPath'] as String,
          hasScript: item['hasScript'] as bool,
        );
      }).toList();
    } catch (_) {
      return null;
    }
  }

  // JsonFileStore 使用原子替换。串行化快照写入，避免快速修改目录时
  // 两次扫描同时写同一个临时文件。
  Future<void> _pending = Future.value();

  Future<void> write(List<String> roots, List<ScanEntry> entries,
      bool Function() isCurrent) {
    _pending = _pending.then((_) async {
      if (!isCurrent()) return;
      try {
        await (await _store()).write({
          'roots': roots,
          'games': [
            for (final e in entries)
              {
                'brandId': e.brandId,
                'brandName': e.brandName,
                'name': e.name,
                'directory': e.directory,
                'dataDirectory': e.dataDirectory,
                'coverPath': e.coverPath,
                'extraDirs': e.extraDirs,
                'scriptPath': e.scriptPath,
                'hasScript': e.hasScript,
              },
          ],
        });
      } catch (_) {
        // 缓存属于优化层，磁盘写入失败仍保留本次扫描结果。
      }
    });
    return _pending;
  }
}
