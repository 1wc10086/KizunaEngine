import 'package:path/path.dart' as p;

/// YU-RIS 单游戏启动配置（宿主偏好，不写进游戏存档）。
///
/// 语义与 Go 侧 `core.YurisLaunchOptions` 一一对应：
///   - `Patch`            → [YurisTextEncoding]，空串表示 `auto`；
///   - `DefaultFontFamily` → [fontFamily]，纯 family 名（不是文件路径），空表示默认；
///   - `InitialFPS`       → [initialFps]，0 表示沿用引擎默认（60）。
///
/// 只有 YU-RIS 品牌读取这三项；其它品牌既看不到入口，协议里也不会出现
/// f135/f136/f137（见 engine_bridge 的 open()）。这里只做"用户选了什么"
/// 的建模与持久化，不模拟引擎的编码探测、字体回退或帧节拍。
enum YurisTextEncoding {
  /// 交给引擎按产物识别（codecs.json → 隧道路线 → 工具签名）。空串上送。
  auto('auto'),

  /// 原版 CP932。
  original('original'),
  gbk('gbk'),
  big5('big5'),
  cp949('cp949'),
  cp1252('cp1252'),
  utf8('utf8'),

  /// CP932 隧道表（游戏根 `sjis_ext.bin`）。
  tunnel('tunnel');

  const YurisTextEncoding(this.wireName);

  /// 稳定的 wire/持久化名字，与 Go 的 `PatchKind.AsStr()` 同名。
  final String wireName;

  /// 上送 OpOpen f135 的取值：auto 是空串（"省略"），其余是路线名。
  String get patchWire => this == YurisTextEncoding.auto ? '' : wireName;

  static YurisTextEncoding fromWire(Object? value) {
    // 与 Go 的 ParsePatchKind 一致地不区分大小写：手改的 JSON 里出现 `GBK`
    // 不应悄悄退回 auto（那会改变编码路线，而不只是显示差异）。
    final name = value is String ? value.trim().toLowerCase() : '';
    for (final encoding in YurisTextEncoding.values) {
      if (encoding.wireName == name) {
        return encoding;
      }
    }
    return YurisTextEncoding.auto;
  }
}

/// 初始帧率上限。
///
/// 注意这不是"承诺的渲染帧率"：Go 侧只是把脚本启动时的 FPS 状态（BootConfig.FPS）
/// 设成这个值，且脚本自己的 FPS 指令会覆盖它；设备与宿主合成也可能低于此值。
/// 所以只提供参考实现里的 30/60/90/120 四档，不提供"自动"以外的自由数值。
enum YurisInitialFps {
  auto(0),
  h30(30),
  h60(60),
  h90(90),
  h120(120);

  const YurisInitialFps(this.fps);

  /// 上送 OpOpen f137 的取值；auto 是 0（省略，引擎默认 60）。
  final int fps;

  static YurisInitialFps fromFps(Object? value) {
    final number = value is num ? value.toInt() : 0;
    for (final option in YurisInitialFps.values) {
      if (option.fps == number && option != YurisInitialFps.auto) {
        return option;
      }
    }
    return YurisInitialFps.auto;
  }
}

/// 字体 family 名的合法性。
///
/// 参考实现（`launch_options.go`）拒绝的形态必须在宿主侧就拦住：它只是
/// family 名字，被当成路径会让引擎的字体目录查找落空，而错误又只进日志。
/// 空串合法（表示"不指定，用游戏自带字体"）。
bool yurisFontFamilyValid(String family) {
  if (family.isEmpty) {
    return true;
  }
  if (family.length > 256) {
    return false;
  }
  if (family.contains('/') || family.contains('\\')) {
    return false;
  }
  for (final unit in family.codeUnits) {
    // C0/C1 控制字符与 DEL：字体名里出现它们只会是误粘贴。
    if (unit < 0x20 || (unit >= 0x7f && unit <= 0x9f)) {
      return false;
    }
  }
  return true;
}

class YurisLaunchConfig {
  const YurisLaunchConfig({
    this.encoding = YurisTextEncoding.auto,
    this.fontFamily = '',
    this.initialFps = YurisInitialFps.auto,
  });

  final YurisTextEncoding encoding;

  /// 纯字体 family 名；空串 = 不指定。
  final String fontFamily;

  final YurisInitialFps initialFps;

  /// 全部为默认值——保存时可以直接删除这条记录，让文件保持"只有改过的游戏"。
  bool get isDefault =>
      encoding == YurisTextEncoding.auto &&
      fontFamily.isEmpty &&
      initialFps == YurisInitialFps.auto;

  YurisLaunchConfig copyWith({
    YurisTextEncoding? encoding,
    String? fontFamily,
    YurisInitialFps? initialFps,
  }) =>
      YurisLaunchConfig(
        encoding: encoding ?? this.encoding,
        fontFamily: fontFamily ?? this.fontFamily,
        initialFps: initialFps ?? this.initialFps,
      );

  @override
  bool operator ==(Object other) =>
      other is YurisLaunchConfig &&
      other.encoding == encoding &&
      other.fontFamily == fontFamily &&
      other.initialFps == initialFps;

  @override
  int get hashCode => Object.hash(encoding, fontFamily, initialFps);

  Map<String, Object?> toJson() => <String, Object?>{
        'patch': encoding.wireName,
        'fontFamily': fontFamily,
        'initialFps': initialFps.fps,
      };

  factory YurisLaunchConfig.fromJson(Map<String, Object?> json) {
    final family = json['fontFamily'];
    final rawFamily = family is String ? family.trim() : '';
    return YurisLaunchConfig(
      encoding: YurisTextEncoding.fromWire(json['patch']),
      // 旧/手改文件里的非法 family 直接丢弃：引擎会拒收，留着只会让每次
      // 启动都多一条日志，界面上也显示一个不会生效的值。
      fontFamily: yurisFontFamilyValid(rawFamily) ? rawFamily : '',
      initialFps: YurisInitialFps.fromFps(json['initialFps']),
    );
  }
}

/// 按游戏目录索引的启动配置表。
///
/// key 是规范化的游戏根路径（[normalizeGameKey]）。选择按目录而不是按
/// 游戏名/封面：同一部作品换封面或改名不该丢配置，而同一个库根下两部
/// 同名作品的目录必须各存各的。
class YurisLaunchStore {
  const YurisLaunchStore([this._games = const <String, YurisLaunchConfig>{}]);

  final Map<String, YurisLaunchConfig> _games;

  bool get isEmpty => _games.isEmpty;

  Map<String, YurisLaunchConfig> get games => Map.unmodifiable(_games);

  /// 目录没有配置时返回默认值（不是 null）：调用方永远不必再写一遍兜底。
  YurisLaunchConfig configFor(String directory) =>
      _games[normalizeGameKey(directory)] ?? const YurisLaunchConfig();

  YurisLaunchStore withConfig(String directory, YurisLaunchConfig config) {
    final key = normalizeGameKey(directory);
    final next = Map<String, YurisLaunchConfig>.from(_games);
    if (config.isDefault) {
      next.remove(key);
    } else {
      next[key] = config;
    }
    return YurisLaunchStore(next);
  }

  Map<String, Object?> toJson() => <String, Object?>{
        'games': <String, Object?>{
          for (final entry in _games.entries) entry.key: entry.value.toJson(),
        },
      };

  factory YurisLaunchStore.fromJson(Map<String, Object?> json) {
    final games = json['games'];
    if (games is! Map) {
      return const YurisLaunchStore();
    }
    final out = <String, YurisLaunchConfig>{};
    for (final entry in games.entries) {
      final key = entry.key;
      final value = entry.value;
      if (key is! String || key.trim().isEmpty || value is! Map) {
        continue;
      }
      final config = YurisLaunchConfig.fromJson(_asStringMap(value));
      if (!config.isDefault) {
        out[normalizeGameKey(key)] = config;
      }
    }
    return YurisLaunchStore(out);
  }
}

/// 持久化键：绝对化的等价路径只保留一份。
///
/// 只调用 `p.normalize` + 去掉末尾分隔符：不做大小写折叠（Linux/Android
/// 路径区分大小写），也不解析软链（配置跟着玩家选择的路径走）。
String normalizeGameKey(String directory) {
  final trimmed = directory.trim();
  if (trimmed.isEmpty) {
    return '';
  }
  var normalized = p.normalize(trimmed);
  while (normalized.length > 1 &&
      (normalized.endsWith('/') || normalized.endsWith('\\'))) {
    normalized = normalized.substring(0, normalized.length - 1);
  }
  return normalized;
}

Map<String, Object?> _asStringMap(Map value) =>
    value.map((key, item) => MapEntry('$key', item));
