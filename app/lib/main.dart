import 'dart:async';
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:fvp/fvp.dart' as fvp;
import 'package:path/path.dart' as p;

import 'app.dart';
import 'core/app_info.dart';
import 'core/diagnostics/crash.dart';
import 'core/platform/app_paths.dart';
import 'core/platform/platform_info.dart';
import 'core/platform/storage_access.dart';
import 'core/settings/settings.dart';
import 'core/text/host_text.dart';
import 'features/library/viewmodel/library_notifier.dart';
import 'features/shortcut/viewmodel/shortcut_notifier.dart';
import 'features/statistics/viewmodel/usage_notifier.dart';
import 'router/router.dart';

void main() {
  runZonedGuarded(() async {
    WidgetsFlutterBinding.ensureInitialized();
    _registerShiinaRioLicenses();
    // 首帧只等这一项（平台 channel 调用，毫秒级）。原先支持目录解析、打开设置仓库、
    // 启动运行日志（含 pruneRunLogs 的目录遍历）都在 runApp 之前串行 await。
    // 桌面没有屏幕方向，只有移动端需要锁竖屏；播放页进入游戏时会再切横屏。
    if (isMobilePlatform) {
      await SystemChrome.setPreferredOrientations(
        const <DeviceOrientation>[DeviceOrientation.portraitUp],
      );
    }
    // 字形光栅化交给 Flutter 文字栈。这里只准备 root isolate 的光栅化服务：
    // C 侧是在 KzcEngineInvoke 的调用线程上同步回调的，NativeCallable 只能由
    // 创建引擎的那个 isolate 安装，所以真正的 installHostText(library, port)
    // 由引擎 worker 在 create() 之前完成（见 core/bridge/engine_bridge.dart）。
    // 服务没建起来时 C++ 侧回退 FreeType，不会崩。
    installHostText();
    // 影片解码器注册必须早于任何 VideoPlayerController 的创建，所以放在启动阶段。
    // Bishop 的 OP / 片尾是 MPEG-1：Android 的 MediaCodec 没有 mpeg1video 解码器，
    // 所以让 fvp（libmdk + FFmpeg）接管 VideoPlayerPlatform。
    //
    // 这里刻意不传 video.decoders：手动给候选列表会把可选解码器限制在列表内，
    // MPEG-1 落到 FFmpeg 的 mpeg1video 才是正确路径，交给 mdk 自己按格式挑更稳。
    // 注册本身只设静态字段、不加载库，开销可忽略（解码器在首次播放时才初始化）。
    fvp.registerWith();
    // 支持目录只解析一次，设置仓库与崩溃目录共用这个 Future。这里不 await：
    // 目录创建与文件读取都延后到首次访问（后台完成），首帧不被文件 I/O 挡住；
    // 设置还没就绪时消费方用默认值（app.dart 用 valueOrDefault 兜底）。
    final support = appPrivateDirectory();
    final repository = SettingsRepository.lazy(
      () async => (await support).path,
    );
    FlutterError.onError = (details) {
      final exception = details.exception;
      final stack = details.stack ?? StackTrace.empty;
      // 崩溃目录同样要等支持目录解析；错误路径不在首帧关键路径上，异步记录即可。
      unawaited(_logCrash(support, exception, stack));
      Zone.current.handleUncaughtError(exception, stack);
    };
    final container = ProviderContainer(
      overrides: [
        settingsRepositoryProvider.overrideWithValue(repository),
      ],
    );
    // 首帧之后再申请存储权限：系统设置页不会盖在启动画面上，每次启动最多一次。
    // 默认游戏根目录在公共存储里（/storage/emulated/0/KizunaEngine），没有
    // MANAGE_EXTERNAL_STORAGE 时扫描结果为空，所以授权成功后要重新扫一遍。
    Future<void> requestStorageAccess() async {
      if (!isAndroidPlatform) {
        return;
      }
      final granted = await requestAllFilesAccessIfNeeded();
      if (granted) {
        container.invalidate(libraryProvider);
      }
    }

    // 桌面快捷方式热启动：应用在跑时点图标，原生侧把目录推过来直接进播放页。
    // 冷启动同一目录在启动 Intent 里，首帧后取（见 _openPendingShortcutGame）。
    container.read(homeShortcutServiceProvider).setOpenGameHandler((dir) async {
      container
          .read(routerProvider)
          .push('/player/${Uri.encodeComponent(dir)}');
    });

    runApp(UncontrolledProviderScope(
      container: container,
      child: const KizunaApp(),
    ));
    WidgetsBinding.instance.addPostFrameCallback((_) {
      unawaited(requestStorageAccess());
      // 应用程序打开计数：每次冷启动恰一次（进程级）。放首帧后而不放在
      // runApp 前，是因为读盘打开仓库不该挡首帧——记一笔的串行写在后台完成。
      // 先 read 一次触发 build() 读盘，record 里的 await future 才有对象可等。
      container.read(usageStatsProvider);
      unawaited(
        container
            .read(usageStatsProvider.notifier)
            .recordAppOpen()
            .then<void>((_) {}, onError: (Object _, StackTrace __) {}),
      );
      unawaited(_openPendingShortcutGame(container));
    });
    // 非关键初始化放到 runApp 之后：运行日志（含 pruneRunLogs 的目录遍历）不参与 UI 启动。
    unawaited(_startRunLog(support));
  }, (error, stack) {
    debugPrint('uncaught zone error: $error');
  });
}

/// 冷启动时若是从桌面快捷方式打开的，先把目录取走并进对应游戏的播放页。
///
/// 目录取走即清空（原生侧同步清掉 pending）：之后每次回前台不会重复打开。
/// 这里没有走 launch intent 的路由参数，因为 Android 侧给不了 Dart 路由表，
/// 用已有容器里的 GoRouter 在首帧后 push 即可，与热启动处理器是同一条路径。
Future<void> _openPendingShortcutGame(ProviderContainer container) async {
  try {
    final service = container.read(homeShortcutServiceProvider);
    final dir = await service.takePendingDir();
    if (dir != null && dir.isNotEmpty) {
      container
          .read(routerProvider)
          .push('/player/${Uri.encodeComponent(dir)}');
    }
  } catch (_) {
    // 无快捷方式通道（非 Android）：没有待打开的游戏，不影响正常启动。
  }
}

Future<void> _startRunLog(Future<Directory> support) async {
  try {
    final directory = await support;
    final runLog = await startRunLog(
      logDirectory: p.join(directory.path, 'logs'),
    );
    runLog?.log('KizunaEngine $kAppVersion starting');
  } catch (_) {
    // 运行日志只是诊断用途，失败不影响游戏。
  }
}

void _registerShiinaRioLicenses() {
  LicenseRegistry.addLicense(() async* {
    const entries = <(String, String)>[
      (
        'OpenShiina contributors (ShiinaRio runtime, GPL-3.0-or-later)',
        'licenses/third_party/shiinario-GPL-3.0.txt',
      ),
      (
        'OpenShiina / GARbro contributors (ShiinaRio archive formats)',
        'licenses/third_party/shiinario-archive-NOTICE.md',
      ),
      (
        'OpenShiina contributors (ShiinaRio runtime data)',
        'licenses/third_party/shiinario-data-NOTICE.md',
      ),
    ];
    for (final (package, asset) in entries) {
      String? text;
      try {
        text = await rootBundle.loadString(asset);
      } catch (_) {
        // Local development builds may run without the manually staged notices;
        // release APK assembly copies the same files into flutter_assets/licenses.
      }
      if (text != null) {
        yield LicenseEntryWithLineBreaks(<String>[package], text);
      }
    }
  });
}

Future<void> _logCrash(
  Future<Directory> support,
  Object error,
  StackTrace stack,
) async {
  try {
    final directory = await support;
    await logCrash(
      error,
      stack,
      crashDirectory: p.join(directory.path, 'crashes'),
    );
  } catch (_) {
    // logCrash 内部已经吞掉写盘失败，这里只兜"支持目录解析失败"。
  }
}
