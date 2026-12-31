import 'package:flutter/material.dart';
import 'package:flutter_m3shapes_extended/flutter_m3shapes_extended.dart'
    show M3EContainer, Shapes;

/// Shared Cookie4Sided badge. Paired secondary roles keep the icon legible in
/// both light and dark schemes; a call site can change size without repainting
/// the shape or restating its palette.
class KizunaCookieIcon extends StatelessWidget {
  const KizunaCookieIcon({
    super.key,
    required this.icon,
    this.size = 40,
    this.iconSize = 20,
    this.color,
    this.iconColor,
  });

  final IconData icon;

  /// 徽章外框边长。
  final double size;

  /// 内部图标尺寸。
  final double iconSize;

  /// 覆盖默认的 `secondaryContainer`（仅少数需要主色强调的场景用）。
  final Color? color;

  /// 覆盖默认的 `onSecondaryContainer`。
  final Color? iconColor;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    return SizedBox(
      width: size,
      height: size,
      child: M3EContainer(
        Shapes.c4SidedCookie,
        width: size,
        height: size,
        color: color ?? scheme.secondaryContainer,
        child: Center(
          child: Icon(
            icon,
            size: iconSize,
            color: iconColor ?? scheme.onSecondaryContainer,
          ),
        ),
      ),
    );
  }
}
