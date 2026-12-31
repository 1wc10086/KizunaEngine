import 'dart:io';
import 'dart:isolate';

import 'package:flutter/services.dart';
import 'package:path/path.dart' as p;

import '../../translation/engine/lua_vm.dart';

/// Lua 决定扇区格式、目录结构及解压算法。Dart 只提供随机读写文件的宿主能力，
/// 在独立 isolate 中执行，避免大镜像阻塞界面动画。
class CdUnpackService {
  Future<Duration> run(String input, String output, String format) async {
    const names = [
      'cd_unpack', 'fat_image', 'codec.text', 'codec.text_tables',
      'codec.text_tables_cp932', 'codec.text_tables_gbk',
    ];
    final modules = <String, String>{
      for (final name in names)
        name: await rootBundle.loadString('assets/lua/${name.replaceAll('.', '/')}.lua'),
    };
    return Isolate.run(() => _unpack(modules, input, output, format));
  }
}

Duration _unpack(Map<String, String> modules, String input, String output, String format) {
  final clock = Stopwatch()..start();
  final root = Directory(output)..createSync(recursive: true);
  final canonicalRoot = root.resolveSymbolicLinksSync();
  final vm = LuaVm(libraryPath: Platform.environment['KIZUNA_LUA_LIBRARY']);
  final files = <int, RandomAccessFile>{};
  var nextId = 0;
  String target(String name) {
    final path = p.normalize(p.join(output, name));
    if (!p.isWithin(p.absolute(output), p.absolute(path))) {
      throw const FormatException('Invalid output path');
    }
    return path;
  }
  void createDirectory(String path) {
    final directory = Directory(path)..createSync(recursive: true);
    final canonical = directory.resolveSymbolicLinksSync();
    if (canonical != canonicalRoot && !p.isWithin(canonicalRoot, canonical)) {
      throw const FormatException('Output directory escapes the selected folder');
    }
  }
  try {
    vm.installHost({
      'mkdir': (v) {
        createDirectory(target(v.string(1)));
        v.push(true);
        return 1;
      },
      'resolve': (v) {
        final requested = v.string(1);
        if (File(requested).existsSync()) {
          v.push(requested);
          return 1;
        }
        // Windows 制作的描述符常使用不同大小写的扩展名；在 Linux/Android
        // 上也需要定位同名配套镜像。
        final fileName = p.basename(requested).toLowerCase();
        final parent = File(requested).parent;
        for (final entry in parent.listSync()) {
          if (entry is File && p.basename(entry.path).toLowerCase() == fileName) {
            v.push(entry.path);
            return 1;
          }
        }
        throw const FormatException('Referenced image file not found');
      },
      'open': (v) {
        final id = ++nextId;
        files[id] = File(v.string(1)).openSync();
        v.push(id); v.push(files[id]!.lengthSync()); return 2;
      },
      'read': (v) {
        final file = files[v.integer(1)]!;
        file.setPositionSync(v.integer(2));
        v.push(file.readSync(v.integer(3))); return 1;
      },
      'create': (v) {
        final path = target(v.string(1));
        final parent = File(path).parent;
        createDirectory(parent.path);
        // 重复运行保留已有文件，避免覆盖用户原始数据。
        var candidate = path;
        var n = 1;
        while (FileSystemEntity.typeSync(candidate, followLinks: false) != FileSystemEntityType.notFound) {
          candidate = '${p.withoutExtension(path)}_${n++}${p.extension(path)}';
        }
        final id = ++nextId;
        files[id] = File(candidate).openSync(mode: FileMode.writeOnly);
        v.push(id); v.push(candidate); return 2;
      },
      'write': (v) {
        files[v.integer(1)]!.writeFromSync(v.bytes(2)); v.push(true); return 1;
      },
      'close': (v) {
        files.remove(v.integer(1))?.closeSync(); v.push(true); return 1;
      },
    });
    for (final entry in modules.entries) {
      vm.preload(entry.key, entry.value);
    }
    vm.loadModule('cd_unpack', 'cd');
    vm.call<Object?>('cd', 'run', [input, format], (v, index) => v.read(index));
    return clock.elapsed;
  } finally {
    for (final file in files.values) {
      file.closeSync();
    }
    vm.close();
  }
}
