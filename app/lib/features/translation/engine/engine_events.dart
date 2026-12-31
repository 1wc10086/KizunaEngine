/// 引擎统计（token / 请求数 / 耗时）。
///
/// 单独放在一个没有 Flutter 依赖的文件里：单元测试和 Lua 运行时都要用它，
/// 而 lua_engine.dart 依赖 rootBundle，测试环境不方便直接构造。
class EngineStats {
  final int promptTokens;
  final int completionTokens;
  final int requests;
  final int failed;
  final int elapsedMs;
  final double unitsPerSecond;

  const EngineStats({
    this.promptTokens = 0,
    this.completionTokens = 0,
    this.requests = 0,
    this.failed = 0,
    this.elapsedMs = 0,
    this.unitsPerSecond = 0,
  });

  factory EngineStats.fromMap(Map<String, Object?> map) => EngineStats(
        promptTokens: (map['promptTokens'] as num?)?.toInt() ?? 0,
        completionTokens: (map['completionTokens'] as num?)?.toInt() ?? 0,
        requests: (map['requests'] as num?)?.toInt() ?? 0,
        failed: (map['failed'] as num?)?.toInt() ?? 0,
        elapsedMs: (map['elapsedMs'] as num?)?.toInt() ?? 0,
        unitsPerSecond: (map['unitsPerSecond'] as num?)?.toDouble() ?? 0,
      );

  @override
  bool operator ==(Object other) =>
      other is EngineStats &&
      other.promptTokens == promptTokens &&
      other.completionTokens == completionTokens &&
      other.requests == requests &&
      other.failed == failed &&
      other.elapsedMs == elapsedMs &&
      other.unitsPerSecond == unitsPerSecond;

  @override
  int get hashCode => Object.hash(
        promptTokens,
        completionTokens,
        requests,
        failed,
        elapsedMs,
        unitsPerSecond,
      );
}
