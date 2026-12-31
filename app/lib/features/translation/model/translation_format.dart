/// A script format identified by the Lua codec registry.
class TranslationFormat {
  const TranslationFormat({required this.featureId, required this.format, required this.name});

  factory TranslationFormat.fromWire(Map<String, Object?> data) => TranslationFormat(
        featureId: data['featureId'] as String,
        format: data['format'] as String,
        name: data['name'] as String,
      );

  final String featureId;
  final String format;
  final String name;
}
