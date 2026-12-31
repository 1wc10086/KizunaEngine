import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:path/path.dart' as p;

import 'lua_vm.dart';

const _maxScriptBytes = 256 * 1024 * 1024;

final luaDataPrimitives = <String, LuaCallback>{
  'json_decode': (vm) {
    vm.push(jsonDecode(vm.string(1)), json: true);
    return 1;
  },
  'json_encode': (vm) {
    vm.push(jsonEncode(vm.read(1)));
    return 1;
  },
  'inflate': (vm) {
    final output = _CappedBytes();
    final decoder = ZLibDecoder().startChunkedConversion(output);
    decoder.add(vm.bytes(1));
    decoder.close();
    vm.push(output.builder.takeBytes());
    return 1;
  },
  'deflate': (vm) {
    vm.push(Uint8List.fromList(ZLibEncoder().convert(vm.bytes(1))));
    return 1;
  },
};

class _CappedBytes implements Sink<List<int>> {
  final builder = BytesBuilder(copy: false);

  @override
  void add(List<int> data) {
    if (builder.length + data.length > _maxScriptBytes) {
      throw const FormatException('Decompressed script exceeds the size limit');
    }
    builder.add(data);
  }

  @override
  void close() {}
}

Future<Uint8List> readScript(File file) async {
  final length = await file.length();
  if (length > _maxScriptBytes) {
    throw const FormatException('Script exceeds the size limit');
  }
  final stream = await file.open();
  try {
    // Read only the measured length: a growing file must not bypass the cap.
    final bytes = await stream.read(length);
    if (bytes.length != length || (await stream.length()) != length) {
      throw const FormatException('The script changed while it was being read');
    }
    return bytes;
  } finally {
    await stream.close();
  }
}

Future<File?> findSidecar(File source, String suffix) async {
  if (!RegExp(r'^\.[a-zA-Z0-9]+$').hasMatch(suffix)) {
    throw const FormatException('Invalid sidecar extension');
  }
  final expected = File(p.setExtension(source.path, suffix));
  if (await expected.exists()) return expected;
  final wanted = p.basename(expected.path).toLowerCase();
  File? match;
  await for (final entity in source.parent.list(followLinks: false)) {
    if (p.basename(entity.path).toLowerCase() != wanted) continue;
    if (!await File(entity.path).exists()) continue;
    if (match != null) throw const FormatException('Ambiguous script companion path');
    match = File(entity.path);
  }
  return match;
}

/// Stage every output in the destination directory before publishing anything.
/// A two-file format cannot be replaced by one rename, so keep rollback copies
/// until both renames have succeeded. The input and its companion are protected.
Future<void> writeScriptOutput({
  required String sourcePath,
  required String targetPath,
  required Uint8List bytes,
  Uint8List? sidecar,
  String? sidecarSuffix,
  required bool Function() isCancelled,
  required void Function() onCommit,
}) async {
  final source = File(p.absolute(sourcePath));
  final target = File(p.absolute(targetPath));
  if (bytes.length > _maxScriptBytes || (sidecar?.length ?? 0) > _maxScriptBytes) {
    throw const FormatException('Encoded script exceeds the size limit');
  }
  if (isCancelled()) return;
  final targetParent = await target.parent.create(recursive: true);
  final targets = <File>[target];
  final payloads = <Uint8List>[bytes];
  final protected = <File>[source];
  if (sidecar != null) {
    if (sidecarSuffix == null || !RegExp(r'^\.[a-zA-Z0-9]+$').hasMatch(sidecarSuffix)) {
      throw const FormatException('Invalid sidecar extension');
    }
    final original = await findSidecar(source, sidecarSuffix);
    if (original != null) protected.add(original);
    targets.add(await findSidecar(target, sidecarSuffix) ?? File(p.setExtension(target.path, sidecarSuffix)));
    payloads.add(sidecar);
  }
  final realParent = await targetParent.resolveSymbolicLinks();
  final originalPaths = await Future.wait(protected.map((file) => file.resolveSymbolicLinks()));
  final checkedPaths = <String>[];
  for (final file in targets) {
    final canonical = p.join(realParent, p.basename(file.path));
    if ([...originalPaths, ...checkedPaths].any((path) => p.equals(path, canonical))) {
      throw const FormatException('Use an output path different from the source');
    }
    checkedPaths.add(canonical);
    final kind = await FileSystemEntity.type(file.path, followLinks: false);
    if (kind != FileSystemEntityType.notFound && kind != FileSystemEntityType.file) {
      throw const FormatException('The output path is not a regular file');
    }
    if (kind == FileSystemEntityType.file) {
      for (final original in protected) {
        if (await FileSystemEntity.identical(file.path, original.path)) {
          throw const FormatException('The output path aliases the source');
        }
      }
    }
  }
  if (isCancelled()) return;

  final staging = await Directory(realParent).createTemp('.kizuna-translation-');
  var keepRecovery = false;
  try {
    final output = <File>[];
    final backups = <File?>[];
    for (var i = 0; i < targets.length; i++) {
      output.add(await File(p.join(staging.path, 'new-$i')).writeAsBytes(payloads[i], flush: true));
      // A single rename does not need rollback; avoid a second full copy.
      backups.add(targets.length > 1 && await targets[i].exists()
          ? await targets[i].copy(p.join(staging.path, 'original-$i'))
          : null);
      if (isCancelled()) return;
    }
    // No await between this check and the renames: cancel cannot race a commit
    // after one of the two files has already been installed.
    var installed = 0;
    try {
      for (var i = 0; i < targets.length; i++) {
        output[i].renameSync(checkedPaths[i]);
        installed++;
      }
    } catch (_) {
      try {
        for (var i = installed - 1; i >= 0; i--) {
          final backup = backups[i];
          if (backup == null) {
            File(checkedPaths[i]).deleteSync();
          } else {
            backup.renameSync(checkedPaths[i]);
          }
        }
      } catch (_) {
        keepRecovery = true;
        throw FileSystemException('Could not restore the previous output; backups are here', staging.path);
      }
      rethrow;
    }
    onCommit();
  } finally {
    if (!keepRecovery) {
      try {
        await staging.delete(recursive: true);
      } on FileSystemException {
        // Cleanup must not turn a committed output into a reported failure.
      }
    }
  }
}
