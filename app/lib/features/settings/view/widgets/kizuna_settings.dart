import 'package:flutter/material.dart';

/// 设置页的统一卡片体系。
///
/// 视觉基线对照 Kazumi 2.4.6 的设置分组（分组标题 + 组内紧凑留白）与
/// Han1mePlus `settings_card_list.dart` 的分段卡片：
///
///  * 一组设置是一列圆角卡片，组内每行之间只隔 2；
///  * 一行的圆角由它在组里的位置决定：组首/组尾是 28，组中间是 4；
///  * 可点击的行在按下时整行圆角过渡到 28（150ms 按下 / 300ms 松开），
///    松手再回到位置圆角；不可点击的行（滑块、纯展示行）保持位置圆角，
///    也不响应水波；
///  * 图标统一用 `KizunaCookieIcon`（secondaryContainer 曲奇形）。
const double kSettingsOuterRadius = 28;
const double kSettingsInnerRadius = 4;
const double kSettingsRowGap = 2;

/// 分组标题、卡片行与普通块的统一横向边距。
///
/// 标题额外缩进 20dp，与卡片内容区的图标左缘严格对齐。
const double kSettingsHorizontalGutter = 16;

/// 一组设置的标题（对齐 Kazumi 的 SectionHeader）。
class SettingsGroupHeader extends StatelessWidget {
  const SettingsGroupHeader({super.key, required this.title});

  final String title;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Padding(
      padding: const EdgeInsets.fromLTRB(
        kSettingsHorizontalGutter + 20,
        0,
        kSettingsHorizontalGutter,
        8,
      ),
      child: Semantics(
        header: true,
        child: Text(
          title,
          style: theme.textTheme.titleSmall?.copyWith(
            color: theme.colorScheme.primary,
            fontWeight: FontWeight.w600,
          ),
        ),
      ),
    );
  }
}

/// 分组设置卡片列表。
///
/// [children] 里 [SettingsCardItem]（及其子类）会被排进同一条分段卡片；
/// 其它任意 widget 会作为普通块放在组下面（例如「关于」页的头部）。
class SettingsCardList extends StatelessWidget {
  const SettingsCardList({
    super.key,
    this.title,
    required this.children,
    this.padding = EdgeInsets.zero,
    this.maxWidth = 1000,
  });

  final String? title;
  final List<Widget> children;
  final EdgeInsetsGeometry padding;

  /// 大屏上卡片列的最大宽度，与 Kazumi 设置页一致。
  final double maxWidth;

  @override
  Widget build(BuildContext context) {
    final rows = children.whereType<SettingsCardItem>().toList(growable: false);
    final blocks = children
        .where((child) => child is! SettingsCardItem)
        .toList(growable: false);
    return Padding(
      padding: padding,
      child: Center(
        child: ConstrainedBox(
          constraints: BoxConstraints(maxWidth: maxWidth),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: <Widget>[
              if (title != null) SettingsGroupHeader(title: title!),
              if (rows.isNotEmpty)
                Padding(
                  padding: const EdgeInsets.symmetric(
                    horizontal: kSettingsHorizontalGutter,
                  ),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: <Widget>[
                      for (var index = 0; index < rows.length; index++) ...<Widget>[
                        if (index > 0) const SizedBox(height: kSettingsRowGap),
                        _SettingsCardRow(
                          first: index == 0,
                          last: index == rows.length - 1,
                          onTap: rows[index].tapHandler,
                          onTapAt: rows[index].tapAtHandler,
                          child: rows[index].buildContent(context),
                        ),
                      ],
                    ],
                  ),
                ),
              for (final block in blocks)
                Padding(
                  padding: const EdgeInsets.symmetric(
                    horizontal: kSettingsHorizontalGutter,
                  ),
                  child: block,
                ),
            ],
          ),
        ),
      ),
    );
  }
}

/// 非变形卡片：工具入口、滑块行、组容器等需要固定形状时使用。
///
/// 包装 Flutter 默认的 Elevated [Card]（elevation 1），不引入第三方
/// 组件，也不对 `Card` 的构造做任何"猜包"式封装。
class KizunaElevatedCard extends StatelessWidget {
  const KizunaElevatedCard({
    super.key,
    required this.child,
    this.borderRadius = const BorderRadius.all(
      Radius.circular(kSettingsOuterRadius),
    ),
    this.color,
    this.onTap,
    this.onTapDown,
    this.onHighlightChanged,
    this.clipBehavior = Clip.antiAlias,
    this.padding = EdgeInsets.zero,
  });

  final Widget child;
  final BorderRadius borderRadius;

  /// 覆盖默认的 surfaceContainerLow（少数需要容器色强调的卡，如创建
  /// 快捷方式页的说明卡）。为空时与设置分组保持同一底色。
  final Color? color;

  final VoidCallback? onTap;
  final void Function(TapDownDetails details)? onTapDown;
  final ValueChanged<bool>? onHighlightChanged;
  final Clip clipBehavior;
  final EdgeInsetsGeometry padding;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final Widget content = Padding(padding: padding, child: child);
    return Card(
      margin: EdgeInsets.zero,
      elevation: 1,
      color: color ?? scheme.surfaceContainerLow,
      shadowColor: scheme.shadow,
      clipBehavior: clipBehavior,
      shape: RoundedRectangleBorder(borderRadius: borderRadius),
      child: (onTap == null && onTapDown == null && onHighlightChanged == null)
          ? content
          : InkWell(
              onTap: onTap,
              onTapDown: onTapDown,
              onHighlightChanged: onHighlightChanged,
              borderRadius: borderRadius,
              child: content,
            ),
    );
  }
}

/// 一条设置行。
///
/// 语义与 `card_settings_ui` 的 navigation/switch/radio 三种 tile 对齐，
/// 但只依赖 Flutter 自己的控件：
///  * [onPressed] 拿得到行的 context（导航、弹菜单都够用）；
///  * [trailing] 是 Switch 且没给 [onPressed] 时，整行点击等于切换开关；
///  * [enabled] 为 false 时置灰并禁用点击（对齐 Han1mePlus）。
class SettingsCardItem extends StatelessWidget {
  const SettingsCardItem({
    super.key,
    required this.title,
    this.subtitle,
    this.leading,
    this.trailing,
    this.onPressed,
    this.onPressedAt,
    this.enabled = true,
  });

  final String title;
  final String? subtitle;

  /// 行首图标；设置页传 `KizunaCookieIcon`，需要别的块时也可直接给 widget。
  final Widget? leading;
  final Widget? trailing;

  /// 普通点击，回调带本行 context。
  final void Function(BuildContext context)? onPressed;

  /// 需要知道点按位置时使用（例如把菜单锚到行下方）。
  final void Function(BuildContext context, Offset globalPosition)? onPressedAt;

  final bool enabled;

  /// 行点击处理（带行 context）。不可点击时为 null。
  void Function(BuildContext context)? get tapHandler {
    if (!enabled) {
      return null;
    }
    if (trailing case final Switch toggle) {
      final onChanged = toggle.onChanged;
      return onChanged == null ? null : (_) => onChanged(!toggle.value);
    }
    final onPressed = this.onPressed;
    return onPressed == null ? null : (context) => onPressed(context);
  }

  void Function(BuildContext, Offset)? get tapAtHandler {
    if (!enabled) {
      return null;
    }
    return onPressedAt;
  }

  /// 行内容。滑块子类会覆写它。
  Widget buildContent(BuildContext context) {
    final theme = Theme.of(context);
    final colors = theme.colorScheme;
    final foreground =
        enabled ? colors.onSurface : colors.onSurface.withValues(alpha: .38);
    final secondary = enabled
        ? colors.onSurfaceVariant
        : colors.onSurface.withValues(alpha: .38);
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 20, vertical: 12),
      child: ConstrainedBox(
        constraints: BoxConstraints(minHeight: subtitle == null ? 44 : 60),
        child: Row(
          children: <Widget>[
            if (leading != null) ...[
              leading!,
              const SizedBox(width: 12),
            ],
            Expanded(
              child: Column(
                mainAxisAlignment: MainAxisAlignment.center,
                crossAxisAlignment: CrossAxisAlignment.start,
                children: <Widget>[
                  Text(
                    title,
                    maxLines: 2,
                    overflow: TextOverflow.ellipsis,
                    style: theme.textTheme.bodyLarge?.copyWith(color: foreground),
                  ),
                  if (subtitle != null) ...[
                    const SizedBox(height: 2),
                    Text(
                      subtitle!,
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                      style:
                          theme.textTheme.bodyMedium?.copyWith(color: secondary),
                    ),
                  ],
                ],
              ),
            ),
            if (trailing != null) ...[
              const SizedBox(width: 12),
              IconTheme.merge(
                data: IconThemeData(color: secondary),
                child: DefaultTextStyle.merge(
                  style: theme.textTheme.bodyMedium?.copyWith(color: secondary),
                  child: trailing!,
                ),
              ),
            ],
          ],
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) => buildContent(context);
}

/// 单选行：整行可点，右侧用单选图标表示当前选中项。
///
/// 不用 Flutter 的 `Radio(groupValue: ...)`：该参数在 3.32 之后已废弃
/// （要求外层套 `RadioGroup`），而这里只需要"点一行即选中"的语义，
/// 由外部传入 [selected] 和 [onSelected] 即可，不依赖废弃 API。
class SettingsRadioItem<T> extends SettingsCardItem {
  SettingsRadioItem({
    super.key,
    required String title,
    String? subtitle,
    Widget? leading,
    required this.value,
    required this.selected,
    required this.onSelected,
  }) : super(
          title: title,
          subtitle: subtitle,
          leading: leading,
          trailing: Icon(
            selected
                ? Icons.radio_button_checked_rounded
                : Icons.radio_button_unchecked_rounded,
          ),
          onPressed: (_) => onSelected(value),
        );

  final T value;
  final bool selected;
  final ValueChanged<T> onSelected;
}

/// 滑块行：拖动时只更新本行显示值，松手才提交（写回设置仓库）。
///
/// 只渲染标题和当前值，滑轨从行首图标横跨到行尾数值。形状固定，不参与
/// 按压变形——拖滑块的时候卡片如果跟着变成 28 圆角，视觉上会像"整行被
/// 按下去"，干扰对滑块位置的判断。
class SettingsSliderItem extends SettingsCardItem {
  SettingsSliderItem({
    super.key,
    required String title,
    Widget? leading,
    required this.value,
    required this.min,
    required this.max,
    required this.divisions,
    required this.labelBuilder,
    required this.onChangeEnd,
  }) : super(title: title, leading: leading);

  final double value;
  final double min;
  final double max;
  final int divisions;
  final String Function(double value) labelBuilder;
  final ValueChanged<double> onChangeEnd;

  @override
  Widget buildContent(BuildContext context) => _SettingsSliderContent(
        title: title,
        leading: leading,
        value: value,
        min: min,
        max: max,
        divisions: divisions,
        labelBuilder: labelBuilder,
        onChangeEnd: onChangeEnd,
      );
}

class _SettingsSliderContent extends StatefulWidget {
  const _SettingsSliderContent({
    required this.title,
    required this.leading,
    required this.value,
    required this.min,
    required this.max,
    required this.divisions,
    required this.labelBuilder,
    required this.onChangeEnd,
  });

  final String title;
  final Widget? leading;
  final double value;
  final double min;
  final double max;
  final int divisions;
  final String Function(double value) labelBuilder;
  final ValueChanged<double> onChangeEnd;

  @override
  State<_SettingsSliderContent> createState() => _SettingsSliderContentState();
}

class _SettingsSliderContentState extends State<_SettingsSliderContent> {
  late double _value = widget.value;

  @override
  void didUpdateWidget(covariant _SettingsSliderContent oldWidget) {
    super.didUpdateWidget(oldWidget);
    // 外部值变了（例如持久化回读）就同步；用户拖动期间外部通常不变。
    if (widget.value != oldWidget.value && widget.value != _value) {
      setState(() => _value = widget.value);
    }
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final colors = theme.colorScheme;
    final labelText = widget.labelBuilder(_value);
    return Padding(
      padding: const EdgeInsets.fromLTRB(20, 12, 20, 6),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          // 标题行：行首图标 + 标题 + 当前值，没有副标题。
          Row(
            children: <Widget>[
              if (widget.leading != null) ...[
                widget.leading!,
                const SizedBox(width: 12),
              ],
              Expanded(
                child: Text(
                  widget.title,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: theme.textTheme.bodyLarge
                      ?.copyWith(color: colors.onSurface),
                ),
              ),
              const SizedBox(width: 12),
              // 值徽章：拖动即时显示，松手后由父级提交。
              Container(
                padding:
                    const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
                decoration: BoxDecoration(
                  color: colors.secondaryContainer,
                  borderRadius: BorderRadius.circular(8),
                ),
                child: Text(
                  labelText,
                  style: theme.textTheme.labelMedium?.copyWith(
                    color: colors.onSecondaryContainer,
                    fontFeatures: const <FontFeature>[
                      FontFeature.tabularFigures(),
                    ],
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 4),
          // 滑轨撑满内容宽度，左端对齐行首图标、右端对齐值徽章。
          // `Slider.padding` 只收窄轨道，控件本身的触控高度不变。
          Slider(
            value: _value.clamp(widget.min, widget.max).toDouble(),
            min: widget.min,
            max: widget.max,
            divisions: widget.divisions,
            label: labelText,
            padding: EdgeInsets.zero,
            showValueIndicator: ShowValueIndicator.never,
            semanticFormatterCallback: (value) => widget.labelBuilder(value),
            onChanged: (value) => setState(() => _value = value),
            onChangeEnd: widget.onChangeEnd,
          ),
        ],
      ),
    );
  }
}

class _RowRadiusTween extends Tween<BorderRadius> {
  _RowRadiusTween({required super.begin, required super.end});

  @override
  BorderRadius lerp(double t) => BorderRadius.lerp(begin, end, t)!;
}

/// 用逐角插值保留组首、组末的弧度。滑块没有 InkWell，拖动时只改变值。
class _SettingsCardRow extends StatefulWidget {
  const _SettingsCardRow({
    required this.first,
    required this.last,
    required this.child,
    this.onTap,
    this.onTapAt,
  });

  final bool first;
  final bool last;
  final Widget child;
  final void Function(BuildContext context)? onTap;
  final void Function(BuildContext context, Offset globalPosition)? onTapAt;

  @override
  State<_SettingsCardRow> createState() => _SettingsCardRowState();
}

class _SettingsCardRowState extends State<_SettingsCardRow> {
  var _pressed = false;
  Offset _tapPosition = Offset.zero;

  bool get _tappable => widget.onTap != null || widget.onTapAt != null;

  BorderRadius get _restRadius => BorderRadius.vertical(
        top: Radius.circular(
          widget.first ? kSettingsOuterRadius : kSettingsInnerRadius,
        ),
        bottom: Radius.circular(
          widget.last ? kSettingsOuterRadius : kSettingsInnerRadius,
        ),
      );

  void _handleTap() {
    final onTapAt = widget.onTapAt;
    if (onTapAt != null) {
      onTapAt(context, _tapPosition);
      return;
    }
    widget.onTap?.call(context);
  }

  @override
  Widget build(BuildContext context) {
    final pressedRadius = _pressed && _tappable
        ? const BorderRadius.all(Radius.circular(kSettingsOuterRadius))
        : _restRadius;
    final duration = MediaQuery.disableAnimationsOf(context)
        // 系统要求减少动画时不做过渡，直接到目标形状。
        ? Duration.zero
        // 按下快、松开慢：Han1mePlus 的 150/300 节奏。
        : Duration(milliseconds: _pressed ? 150 : 300);
    return TweenAnimationBuilder<BorderRadius>(
      tween: _RowRadiusTween(begin: _restRadius, end: pressedRadius),
      duration: duration,
      curve: Curves.easeOutCubic,
      child: widget.child,
      builder: (context, radius, child) => KizunaElevatedCard(
        borderRadius: radius,
        onTap: _tappable ? _handleTap : null,
        onTapDown: _tappable
            ? (details) => _tapPosition = details.globalPosition
            : null,
        onHighlightChanged:
            _tappable ? (value) => setState(() => _pressed = value) : null,
        child: child!,
      ),
    );
  }
}
