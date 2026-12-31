import 'package:flutter/material.dart';
import 'package:kizuna_engine/core/widgets/kizuna_cookie_icon.dart';

import '../../settings/view/widgets/kizuna_settings.dart';

/// 工具入口卡片。
///
/// 视觉要点：
///  * 固定形状的 Elevated 卡片，圆角 28，走共享的 [KizunaElevatedCard]，
///    与设置分组的组首/组尾圆角一致；
///  * 图标用共享的 [KizunaCookieIcon]（secondaryContainer 曲奇形），
///    不再各页各写一套配色。
class ToolCard extends StatelessWidget {
  const ToolCard({
    super.key,
    required this.icon,
    required this.title,
    required this.description,
    this.onTap,
    this.color,
  });

  final IconData icon;
  final String title;
  final String description;

  /// 点击回调；为空表示这张卡只是说明（创建快捷方式页的顶部卡就是这种），
  /// 此时不显示尾部箭头，也不响应水波。
  final VoidCallback? onTap;

  /// 覆盖默认卡片底色（如 primaryContainer）。
  final Color? color;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    return KizunaElevatedCard(
      color: color,
      onTap: onTap,
      padding: const EdgeInsets.fromLTRB(16, 14, 12, 14),
      child: Row(
        children: <Widget>[
          KizunaCookieIcon(icon: icon, size: 48, iconSize: 24),
          const SizedBox(width: 16),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              mainAxisSize: MainAxisSize.min,
              children: <Widget>[
                Text(title, style: Theme.of(context).textTheme.titleMedium),
                const SizedBox(height: 2),
                Text(
                  description,
                  style: Theme.of(context).textTheme.bodySmall?.copyWith(
                    color: scheme.onSurfaceVariant,
                  ),
                ),
              ],
            ),
          ),
          if (onTap != null)
            Icon(Icons.chevron_right_rounded, color: scheme.onSurfaceVariant),
        ],
      ),
    );
  }
}
