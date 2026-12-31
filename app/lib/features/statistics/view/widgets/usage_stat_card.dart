import 'dart:math' as math;

import 'package:flutter/material.dart';

/// 使用统计页的一张统计卡。
///
/// 版式对齐 ImageToolbox 使用情况界面的 UsageStatisticSummaryItem：
/// 左边一个图标，右边上排是数值（titleMedium + 半粗）、下排是说明
/// （labelSmall，65% 内容色）。区别是我们一张一行全宽（需求如此），
/// 不像那边用 FlowRow 两列并排。
class UsageStatCard extends StatelessWidget {
  const UsageStatCard({
    super.key,
    required this.icon,
    required this.value,
    required this.label,
  });

  final IconData icon;

  /// 大号数值（次数 / 天数 / 时间）。
  final String value;

  /// 数值下方的说明。
  final String label;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final contentColor = scheme.onTertiaryContainer;
    return Material(
      color: scheme.tertiaryContainer,
      shape: const WavyRoundedBorder(radius: 20, wave: 3),
      clipBehavior: Clip.antiAlias,
      child: Padding(
        padding: const EdgeInsets.all(12),
        child: Row(
          children: <Widget>[
            Icon(icon, color: contentColor),
            const SizedBox(width: 10),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                mainAxisSize: MainAxisSize.min,
                children: <Widget>[
                  Text(
                    value,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: theme.textTheme.titleMedium?.copyWith(
                      fontWeight: FontWeight.w600,
                      color: contentColor,
                    ),
                  ),
                  Text(
                    label,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: theme.textTheme.labelSmall?.copyWith(
                      color: contentColor.withValues(alpha: .65),
                    ),
                  ),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }
}

/// 直边带正弦微起伏的圆角矩形边框（"波浪状"卡片轮廓）。
///
/// 复刻 ImageToolbox 的 AutoCornersShape(Wavy)：那边是 Compose 的
/// WavyShape（角部起伏）；这里用 Flutter 的 OutlinedBorder 自己拼路径：
/// 四个直边向内做半个正弦波（波峰朝卡内，始终不超出控件边界、
/// 不会被父级裁掉），四个角仍是四分之一圆弧。
/// 波幅只有 3px，起伏看得见但不影响圆角观感与内容排布。
class WavyRoundedBorder extends OutlinedBorder {
  const WavyRoundedBorder({
    super.side = BorderSide.none,
    this.radius = 20,
    this.wave = 3,
  });

  /// 圆角半径（dp，与参考项目 Wavy 的 20dp 对齐）。
  final double radius;

  /// 直边起伏的波幅（dp）。
  final double wave;

  @override
  EdgeInsetsGeometry get dimensions => EdgeInsets.zero;

  @override
  Path getInnerPath(Rect rect, {TextDirection? textDirection}) {
    // 内路径只用于边框内侧裁剪；本类给无边框卡片用，给一个等比例的近似即可。
    return getOuterPath(rect.deflate(wave), textDirection: textDirection);
  }

  @override
  Path getOuterPath(Rect rect, {TextDirection? textDirection}) {
    final double halfShort = math.min(rect.width, rect.height) / 2;
    final double r = radius.clamp(0, halfShort).toDouble();
    final double a = wave.clamp(0, halfShort).toDouble();
    final path = Path()..moveTo(rect.left + r, rect.top);
    _wavyEdge(
      path,
      from: Offset(rect.left + r, rect.top),
      to: Offset(rect.right - r, rect.top),
      bulge: Offset(0, a),
    );
    path.quadraticBezierTo(rect.right, rect.top, rect.right, rect.top + r);
    _wavyEdge(
      path,
      from: Offset(rect.right, rect.top + r),
      to: Offset(rect.right, rect.bottom - r),
      bulge: Offset(-a, 0),
    );
    path.quadraticBezierTo(rect.right, rect.bottom, rect.right - r, rect.bottom);
    _wavyEdge(
      path,
      from: Offset(rect.right - r, rect.bottom),
      to: Offset(rect.left + r, rect.bottom),
      bulge: Offset(0, -a),
    );
    path.quadraticBezierTo(rect.left, rect.bottom, rect.left, rect.bottom - r);
    _wavyEdge(
      path,
      from: Offset(rect.left, rect.bottom - r),
      to: Offset(rect.left, rect.top + r),
      bulge: Offset(a, 0),
    );
    path.quadraticBezierTo(rect.left, rect.top, rect.left + r, rect.top);
    path.close();
    return path;
  }

  /// 直边采样：半个正弦波，[bulge] 是朝卡内的法向方向。
  void _wavyEdge(
    Path path, {
    required Offset from,
    required Offset to,
    required Offset bulge,
  }) {
    const steps = 12;
    for (var i = 1; i <= steps; i++) {
      final t = i / steps;
      final point = Offset.lerp(from, to, t)! +
          bulge * math.sin(math.pi * t);
      path.lineTo(point.dx, point.dy);
    }
  }

  @override
  OutlinedBorder scale(double t) {
    return WavyRoundedBorder(
      side: side.scale(t),
      radius: radius * t,
      wave: wave * t,
    );
  }

  // Flutter 3.47 的 OutlinedBorder 把 copyWith/paint 设成抽象成员，
  // 每个子类必须自带实现（旧版本走基类默认）。
  @override
  OutlinedBorder copyWith({BorderSide? side}) {
    return WavyRoundedBorder(
      side: side ?? this.side,
      radius: radius,
      wave: wave,
    );
  }

  @override
  void paint(Canvas canvas, Rect rect, {TextDirection? textDirection}) {
    switch (side.style) {
      case BorderStyle.none:
        break;
      case BorderStyle.solid:
        canvas.drawPath(
          getOuterPath(rect, textDirection: textDirection),
          side.toPaint(),
        );
        break;
    }
  }

  @override
  bool operator ==(Object other) =>
      other is WavyRoundedBorder &&
      other.radius == radius &&
      other.wave == wave &&
      other.side == side;

  @override
  int get hashCode => Object.hash(radius, wave, side);
}
