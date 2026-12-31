enum AppThemeMode { system, light, dark }

enum AppLanguage { system, zh, en }

/// 帧率上限。
///
/// auto = 不做固定限流（按设备刷新率与引擎节拍）；其余四档是硬性上限。
/// 用枚举而不是裸 int：持久化按名字存储，新增档位不会让旧档位的语义漂移
/// （30/60/90/120 是显示器标准刷新率，但"自动"必须是独立状态）。
enum AppFrameRate { auto, h120, h90, h60, h30 }

extension AppFrameRateX on AppFrameRate {
  /// 上限帧率；auto 返回 0（不限流）。
  int get hz => switch (this) {
        AppFrameRate.auto => 0,
        AppFrameRate.h120 => 120,
        AppFrameRate.h90 => 90,
        AppFrameRate.h60 => 60,
        AppFrameRate.h30 => 30,
      };

  /// 对应的合成间隔毫秒；auto 返回 0（不限流）。
  ///
  /// 由 hz 推导而不是逐档写死：以后加 144/240 档时不必回来改这里。
  int get intervalMs => hz == 0 ? 0 : (1000 / hz).round();
}

const String _defaultPaletteId = 'purple';

class AppSettings {
  final String? gameRoot;
  final List<String>? gameRoots;
  List<String> get roots => gameRoots ?? [if (gameRoot != null && gameRoot!.isNotEmpty) gameRoot!];
  final bool showMessageFrame;
  final bool autoUpdateCheck;
  final AppThemeMode themeMode;
  final String themePaletteId;
  final bool amoled;
  final double fontScale;
  final AppLanguage language;
  final AppFrameRate frameRate;

  const AppSettings({
    this.gameRoot,
    this.gameRoots,
    this.showMessageFrame = true,
    this.autoUpdateCheck = true,
    this.themeMode = AppThemeMode.system,
    this.themePaletteId = _defaultPaletteId,
    this.amoled = false,
    this.fontScale = 1,
    this.language = AppLanguage.system,
    this.frameRate = AppFrameRate.auto,
  });

  AppSettings copyWith({
    String? gameRoot,
    List<String>? gameRoots,
    bool clearGameRoot = false,
    bool? showMessageFrame,
    bool? autoUpdateCheck,
    AppThemeMode? themeMode,
    String? themePaletteId,
    bool? amoled,
    double? fontScale,
    AppLanguage? language,
    AppFrameRate? frameRate,
  }) =>
      AppSettings(
        gameRoots: gameRoots ?? this.gameRoots,
        gameRoot: clearGameRoot ? null : (gameRoot ?? this.gameRoot),
        showMessageFrame: showMessageFrame ?? this.showMessageFrame,
        autoUpdateCheck: autoUpdateCheck ?? this.autoUpdateCheck,
        themeMode: themeMode ?? this.themeMode,
        themePaletteId: themePaletteId ?? this.themePaletteId,
        amoled: amoled ?? this.amoled,
        fontScale: _clampFontScale(fontScale ?? this.fontScale),
        language: language ?? this.language,
        frameRate: frameRate ?? this.frameRate,
      );

  Map<String, Object?> toJson() => <String, Object?>{
        'gameRoot': gameRoot,
        'gameRoots': gameRoots,
        'showMessageFrame': showMessageFrame,
        'autoUpdateCheck': autoUpdateCheck,
        'themeMode': themeMode.name,
        'themePaletteId': themePaletteId,
        'amoled': amoled,
        'fontScale': fontScale,
        'language': language.name,
        'frameRate': frameRate.name,
      };

  factory AppSettings.fromJson(Map<String, Object?> json) {
    final root = json['gameRoot'];
    return AppSettings(
      gameRoots: json["gameRoots"] is List
          ? (json["gameRoots"] as List).whereType<String>().toList()
          : null,
      gameRoot: root is String && root.isNotEmpty ? root : null,
      // 旧设置文件里没有这个键时也按"开启"处理：引擎渲染的消息窗口是默认形态，
      // 只有玩家显式关过才回落到 Flutter 的 MessageBox。
      showMessageFrame: _asBool(json['showMessageFrame'], true),
      autoUpdateCheck: _asBool(json['autoUpdateCheck'], true),
      themeMode: _asThemeMode(json['themeMode']),
      themePaletteId: _asPaletteId(json['themePaletteId']),
      amoled: _asBool(json['amoled'], false),
      fontScale: _clampFontScale(_asDouble(json['fontScale'], 1)),
      language: _asLanguage(json['language']),
      // 旧设置没有这个键 ⇒ 默认"自动"（不限流），保持既有行为。
      frameRate: _asFrameRate(json['frameRate']),
    );
  }

  static double _asDouble(Object? value, double fallback) {
    if (value is num) {
      final converted = value.toDouble();
      return converted.isFinite ? converted : fallback;
    }
    return fallback;
  }

  static bool _asBool(Object? value, bool fallback) =>
      value is bool ? value : fallback;

  static String _asPaletteId(Object? value) =>
      value is String && value.isNotEmpty ? value : _defaultPaletteId;

  static AppThemeMode _asThemeMode(Object? value) {
    final name = value is String ? value : '';
    return AppThemeMode.values.firstWhere(
      (mode) => mode.name == name,
      orElse: () => AppThemeMode.system,
    );
  }

  static AppLanguage _asLanguage(Object? value) {
    final name = value is String ? value : '';
    return AppLanguage.values.firstWhere(
      (language) => language.name == name,
      orElse: () => AppLanguage.system,
    );
  }

  static AppFrameRate _asFrameRate(Object? value) {
    final name = value is String ? value : '';
    return AppFrameRate.values.firstWhere(
      (rate) => rate.name == name,
      orElse: () => AppFrameRate.auto,
    );
  }

  static double _clampFontScale(double value) {
    if (!value.isFinite) {
      return 1;
    }
    if (value < 0.8) {
      return 0.8;
    }
    if (value > 1.5) {
      return 1.5;
    }
    return value;
  }
}
