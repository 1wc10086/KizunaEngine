import 'package:flutter/material.dart';

/// FlClash 风格的设置卡片。
///
/// 逐值复刻 `项目参考/FlClash-0.8.91/lib/widgets/card.dart` 的 CommonCard：
/// * 圆角 14，用 `RoundedSuperellipseBorder`（iOS 式超椭圆，比普通圆角更"软"）；
/// * 未选中填充 `surfaceContainerLow`、描边 `surfaceContainerHighest`；
/// * 选中填充 `secondaryContainer`、描边 `primary`；
/// * 整体是 OutlinedButton（能自带水波/焦点/悬停的三态描边）。
///
/// 为什么不用 Card + InkWell：OutlinedButton 已经把 pressed/hovered/focused
/// 三种状态下的描边高亮做好了，自己写一遍反而容易漏掉键盘焦点。
class KizunaCard extends StatelessWidget {
  const KizunaCard({
    super.key,
    required this.child,
    this.isSelected = false,
    this.onPressed,
    this.radius = 14,
    this.padding = EdgeInsets.zero,
  });

  final Widget child;
  final bool isSelected;
  final VoidCallback? onPressed;
  final double radius;
  final EdgeInsetsGeometry padding;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final hoverColor = isSelected
        ? scheme.primary.withValues(alpha: 0.8)
        : scheme.primary.withValues(alpha: 0.6);
    return OutlinedButton(
      onPressed: onPressed,
      style: ButtonStyle(
        padding: WidgetStatePropertyAll<EdgeInsetsGeometry>(padding),
        shape: WidgetStatePropertyAll<OutlinedBorder>(
          RoundedSuperellipseBorder(
            borderRadius: BorderRadius.circular(radius),
          ),
        ),
        iconColor: WidgetStatePropertyAll<Color>(scheme.primary),
        iconSize: const WidgetStatePropertyAll<double>(20),
        backgroundColor: WidgetStateProperty.resolveWith((states) {
          if (isSelected) {
            return scheme.secondaryContainer;
          }
          return scheme.surfaceContainerLow;
        }),
        foregroundColor: WidgetStateProperty.resolveWith((states) {
          if (isSelected) {
            return scheme.onSecondaryContainer;
          }
          return scheme.onSurfaceVariant;
        }),
        side: WidgetStateProperty.resolveWith((states) {
          if (states.contains(WidgetState.hovered) ||
              states.contains(WidgetState.focused) ||
              states.contains(WidgetState.pressed)) {
            return BorderSide(color: hoverColor);
          }
          return BorderSide(
            color: isSelected ? scheme.primary : scheme.surfaceContainerHighest,
          );
        }),
        // 默认的 M3 按钮有 24 的内边距与最小尺寸，会把卡片撑得很高。
        minimumSize: const WidgetStatePropertyAll<Size>(Size.zero),
        tapTargetSize: MaterialTapTargetSize.shrinkWrap,
        visualDensity: VisualDensity.standard,
      ),
      child: child,
    );
  }
}

/// 卡片内容：标题 + 可选的若干信息行 + 右上角的操作区。
///
/// 对齐 FlClash 的 ProfileItem：标题 `titleMedium` 单行省略；下面每行是
/// 一个 icon + label + value（对应它的"上传/下载流量"两行）；trailing 固定
/// 40x40，留给「⋮」菜单。
class KizunaCardBody extends StatelessWidget {
  const KizunaCardBody({
    super.key,
    required this.title,
    this.lines = const <KizunaCardLine>[],
    this.trailing,
  });

  final String title;
  final List<KizunaCardLine> lines;
  final Widget? trailing;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 12, 4, 12),
        child: Row(
          crossAxisAlignment: CrossAxisAlignment.center,
          children: <Widget>[
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                mainAxisSize: MainAxisSize.min,
                children: <Widget>[
                  Text(
                    title,
                    style: theme.textTheme.titleMedium,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                  ),
                  if (lines.isNotEmpty) const SizedBox(height: 8),
                  for (final line in lines)
                    Padding(
                      padding: const EdgeInsets.only(top: 2),
                      child: _InfoLine(line: line),
                    ),
                ],
              ),
            ),
            if (trailing != null)
              SizedBox(
                width: 40,
                height: 40,
                child: Center(child: trailing),
              ),
          ],
      ),
    );
  }
}

/// 卡片里的一行信息：左 icon + 标签，右侧值。
class KizunaCardLine {
  final IconData icon;
  final String label;
  final String value;

  const KizunaCardLine({
    required this.icon,
    required this.label,
    required this.value,
  });
}

class _InfoLine extends StatelessWidget {
  const _InfoLine({required this.line});

  final KizunaCardLine line;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final light = theme.colorScheme.onSurfaceVariant.withValues(alpha: 0.7);
    return Row(
      children: <Widget>[
        Icon(line.icon, size: 16, color: light),
        const SizedBox(width: 6),
        Text(
          line.label,
          style: theme.textTheme.bodySmall?.copyWith(color: light),
          maxLines: 1,
          overflow: TextOverflow.ellipsis,
        ),
        const Spacer(),
        Flexible(
          child: Text(
            line.value,
            style: theme.textTheme.bodySmall,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            textAlign: TextAlign.end,
          ),
        ),
      ],
    );
  }
}

/// FlClash 风格的仪表盘卡片：左上角小号标题（icon + 文字）+ 内容区。
///
/// 对应 FlClash `CommonCard(info: Info(label, iconData), child: ...)` 的布局：
/// 标题用 `titleSmall` + `onSurfaceVariant`，内容区正常颜色、比标题更醒目。
class KizunaStatCard extends StatelessWidget {
  const KizunaStatCard({
    super.key,
    required this.icon,
    required this.label,
    required this.child,
    this.onPressed,
  });

  final IconData icon;
  final String label;
  final Widget child;
  final VoidCallback? onPressed;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return KizunaCard(
      onPressed: onPressed,
      padding: const EdgeInsets.fromLTRB(16, 12, 16, 14),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        mainAxisSize: MainAxisSize.min,
        children: <Widget>[
          Row(
            children: <Widget>[
              Icon(icon, size: 18, color: scheme.onSurfaceVariant),
              const SizedBox(width: 8),
              Expanded(
                child: Text(
                  label,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: theme.textTheme.titleSmall?.copyWith(
                    color: scheme.onSurfaceVariant,
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 10),
          child,
        ],
      ),
    );
  }
}
