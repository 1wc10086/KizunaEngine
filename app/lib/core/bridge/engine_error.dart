import 'protocol_consts.dart';

class NativeEngineLaunchException implements Exception {
  const NativeEngineLaunchException(this.library, this.detail);

  final String library;
  final String detail;

  @override
  String toString() => '$library: $detail';
}

class KzEngineException implements Exception {
  final String message;
  // 状态码随异常带出：frame() 必须区分"旧库不认识 OpFrame(37)"（StatusBadRequest）与真正的
  // 引擎错误（未 open、已 dispose…），后者若被当成"不支持"就会永久降级到旧三连 RPC。
  final int status;
  const KzEngineException(this.message, [this.status = KzStatus.error]);

  @override
  String toString() => 'KzEngineException: $message';
}

