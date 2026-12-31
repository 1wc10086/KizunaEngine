/// 翻译预设的接口类型。
///
/// 为什么用枚举而不是原来的 `apiSpec` 整数：类型决定请求线格式
/// （OpenAI Chat / OpenAI Responses / Anthropic / Gemini 四套 body 完全不同），
/// 用整数下标当枚举用，加一种协议时所有旧数据都会整体偏移。枚举按名字持久化，
/// 新值追加在后面不会改变既有含义。
enum TranslatorApiKind {
  openAiChat,
  openAiResponses,
  anthropicMessages,
  googleGemini,
}

extension TranslatorApiKindX on TranslatorApiKind {
  /// 持久化用名字；未知值回落 openAiChat（旧配置迁移时的默认）。
  static TranslatorApiKind parse(String? name) {
    for (final kind in TranslatorApiKind.values) {
      if (kind.name == name) {
        return kind;
      }
    }
    return TranslatorApiKind.openAiChat;
  }

  /// 给 Lua / 界面看的线名。Lua 侧按这个名字分派请求构造器。
  String get wireName => switch (this) {
        TranslatorApiKind.openAiChat => 'openai_chat',
        TranslatorApiKind.openAiResponses => 'openai_responses',
        TranslatorApiKind.anthropicMessages => 'anthropic_messages',
        TranslatorApiKind.googleGemini => 'gemini',
      };
}

/// Retained prompt preferences from existing settings. The Lua speed profile,
/// not the stored JSON, determines concurrency, chunk size and Japanese retry.
class TranslatorParameters {
  final String targetLanguage;
  final double temperature;
  final String glossary;
  final int contextLines;

  const TranslatorParameters({
    this.targetLanguage = '简体中文',
    this.temperature = 0.7,
    this.glossary = '',
    this.contextLines = 4,
  });

  Map<String, Object?> toJson() => <String, Object?>{
        'targetLanguage': targetLanguage,
        'temperature': temperature,
        'glossary': glossary,
        'contextLines': contextLines,
      };

  factory TranslatorParameters.fromJson(Map<String, Object?> json) =>
      TranslatorParameters(
        targetLanguage: json['targetLanguage'] as String? ?? '简体中文',
        temperature: (json['temperature'] as num?)?.toDouble() ?? 0.7,
        glossary: json['glossary'] as String? ?? '',
        contextLines: (json['contextLines'] as num?)?.toInt() ?? 4,
      );
}

/// 一个模型预设（接口 + 地址 + 模型 + key）。
///
/// `label` 是卡片的标题；`apiKind` 决定 Lua 用哪套请求协议；`baseUrl` 允许
/// 用户填到 `/v1` 或 `/v1beta` 层，Lua 侧会对已带版本的地址跳过补全。
class TranslatorPreset {
  final String id;
  final String name;
  final TranslatorApiKind apiKind;
  final String baseUrl;
  final String model;
  final String apiKey;

  const TranslatorPreset({
    required this.id,
    required this.name,
    required this.apiKind,
    required this.baseUrl,
    required this.model,
    required this.apiKey,
  });

  TranslatorPreset copyWith({
    String? name,
    TranslatorApiKind? apiKind,
    String? baseUrl,
    String? model,
    String? apiKey,
  }) =>
      TranslatorPreset(
        id: id,
        name: name ?? this.name,
        apiKind: apiKind ?? this.apiKind,
        baseUrl: baseUrl ?? this.baseUrl,
        model: model ?? this.model,
        apiKey: apiKey ?? this.apiKey,
      );

  Map<String, Object?> toJson() => <String, Object?>{
        'id': id,
        'name': name,
        'apiKind': apiKind.name,
        'baseUrl': baseUrl,
        'model': model,
        'apiKey': apiKey,
      };

  factory TranslatorPreset.fromJson(Map<String, Object?> json) =>
      TranslatorPreset(
        id: json['id'] as String? ?? '',
        name: json['name'] as String? ?? '',
        // 旧版本的 apiSpec 是 0/1/2（openai/google/claude），这里兼容迁移。
        apiKind: _apiKindFromJson(json),
        baseUrl: json['baseUrl'] as String? ?? '',
        model: json['model'] as String? ?? '',
        apiKey: json['apiKey'] as String? ?? '',
      );
}

TranslatorApiKind _apiKindFromJson(Map<String, Object?> json) {
  final raw = json['apiKind'];
  if (raw is String) {
    return TranslatorApiKindX.parse(raw);
  }
  // 旧 schema：apiSpec 0=openai 兼容, 1=google, 2=claude。
  return switch ((json['apiSpec'] as num?)?.toInt()) {
    1 => TranslatorApiKind.googleGemini,
    2 => TranslatorApiKind.anthropicMessages,
    _ => TranslatorApiKind.openAiChat,
  };
}

/// 剧本文件的翻译档位。
///
/// 三档只改变"速度/质量"的权衡：正常走完整流水线；快速降低重试与通检；
/// 极速进一步放大分块、砍掉通检。具体取值由 Lua 脚本映射，Dart 只存档位名。
enum TranslatorSpeed { normal, fast, turbo }

extension TranslatorSpeedX on TranslatorSpeed {
  static TranslatorSpeed parse(String? name) {
    for (final speed in TranslatorSpeed.values) {
      if (speed.name == name) {
        return speed;
      }
    }
    return TranslatorSpeed.normal;
  }
}

/// 一个待翻译的剧本文件。
///
/// `formatFeatureId` 由内核探测得到（不同品牌的格式集合不同）；
/// `outputPath` 是写回目标；`speed` 是这单文件的翻译档位。
class TranslatorStoredFile {
  final String inputPath;
  final String outputPath;
  final String formatFeatureId;
  final String formatName;
  final TranslatorSpeed speed;

  const TranslatorStoredFile({
    required this.inputPath,
    required this.outputPath,
    required this.formatFeatureId,
    required this.formatName,
    this.speed = TranslatorSpeed.normal,
  });

  TranslatorStoredFile copyWith({
    String? inputPath,
    String? outputPath,
    String? formatFeatureId,
    String? formatName,
    TranslatorSpeed? speed,
  }) =>
      TranslatorStoredFile(
        inputPath: inputPath ?? this.inputPath,
        outputPath: outputPath ?? this.outputPath,
        formatFeatureId: formatFeatureId ?? this.formatFeatureId,
        formatName: formatName ?? this.formatName,
        speed: speed ?? this.speed,
      );

  Map<String, Object?> toJson() => <String, Object?>{
        'inputPath': inputPath,
        'outputPath': outputPath,
        'formatFeatureId': formatFeatureId,
        'formatName': formatName,
        'speed': speed.name,
      };

  factory TranslatorStoredFile.fromJson(Map<String, Object?> json) =>
      TranslatorStoredFile(
        inputPath: json['inputPath'] as String? ?? '',
        outputPath: json['outputPath'] as String? ?? '',
        formatFeatureId: json['formatFeatureId'] as String? ?? '',
        formatName: json['formatName'] as String? ?? '',
        speed: TranslatorSpeedX.parse(json['speed'] as String?),
      );
}

class TranslatorSettings {
  final List<TranslatorPreset> presets;
  final TranslatorParameters parameters;
  final List<TranslatorStoredFile> recentFiles;

  const TranslatorSettings({
    this.presets = const <TranslatorPreset>[],
    this.parameters = const TranslatorParameters(),
    this.recentFiles = const <TranslatorStoredFile>[],
  });

  TranslatorSettings copyWith({
    List<TranslatorPreset>? presets,
    TranslatorParameters? parameters,
    List<TranslatorStoredFile>? recentFiles,
  }) =>
      TranslatorSettings(
        presets: presets ?? this.presets,
        parameters: parameters ?? this.parameters,
        recentFiles: recentFiles ?? this.recentFiles,
      );

  Map<String, Object?> toJson() => <String, Object?>{
        'presets': presets.map((preset) => preset.toJson()).toList(),
        'parameters': parameters.toJson(),
        'recentFiles': recentFiles.map((file) => file.toJson()).toList(),
      };

  factory TranslatorSettings.fromJson(Map<String, Object?> json) =>
      TranslatorSettings(
        presets: _decodePresets(json['presets']),
        parameters: _decodeParameters(json['parameters']),
        recentFiles: _decodeStoredFiles(json['recentFiles']),
      );
}

Map<String, Object?>? _asJsonMap(Object? value) {
  if (value is Map<String, Object?>) {
    return value;
  }
  if (value is Map) {
    return value.map((key, item) => MapEntry('$key', item));
  }
  return null;
}

TranslatorParameters _decodeParameters(Object? value) {
  final map = _asJsonMap(value);
  if (map == null) {
    return const TranslatorParameters();
  }
  try {
    return TranslatorParameters.fromJson(map);
  } catch (_) {
    return const TranslatorParameters();
  }
}

List<TranslatorPreset> _decodePresets(Object? value) {
  if (value is! List) {
    return const <TranslatorPreset>[];
  }
  final out = <TranslatorPreset>[];
  for (final entry in value) {
    final map = _asJsonMap(entry);
    if (map != null) {
      try {
        out.add(TranslatorPreset.fromJson(map));
      } catch (_) {
        continue;
      }
    }
  }
  return out;
}

List<TranslatorStoredFile> _decodeStoredFiles(Object? value) {
  if (value is! List) {
    return const <TranslatorStoredFile>[];
  }
  final out = <TranslatorStoredFile>[];
  for (final entry in value) {
    final map = _asJsonMap(entry);
    if (map != null) {
      try {
        out.add(TranslatorStoredFile.fromJson(map));
      } catch (_) {
        continue;
      }
    }
  }
  return out;
}
