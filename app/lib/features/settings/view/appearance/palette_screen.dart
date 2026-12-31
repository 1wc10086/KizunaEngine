import 'dart:async';
import 'dart:math' as math;

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kizuna_engine/core/settings/settings_snapshot.dart';
import 'package:kizuna_engine/core/theme/palette.dart';
import 'package:kizuna_engine/core/widgets/kizuna_cookie_icon.dart';
import 'package:kizuna_engine/l10n/app_localizations.dart';

import '../../viewmodel/settings_notifier.dart';
import '../widgets/settings_scaffold.dart';
import 'palette_labels.dart';

/// 配色方案页：种子色网格（布局复刻 Kazumi 的 ThemeColorPage）。
///
/// 与 Kazumi 的一致性：窄屏 3 列 / 宽屏 5 列、间距 8、卡片高度为格宽的
/// 1.1 倍；卡片上 2/3 是主色（标签在左下、选中对勾徽章在右上）、下 1/3
/// 是 primaryContainer 与 tertiaryContainer 两个辅色块；圆角在未选中
/// 时随交互态在 16（静止）/20（悬停）/28（按下或聚焦）间变化，选中恒 28。
/// 唯一的差别：本应用没有"跟随系统动态色"这个设置项，所以没有系统卡，
/// 网格里只有种子色卡。动画用 easeOutCubic/easeOutBack 近似其
/// SpringBuilder 的弹簧曲线，避免引入参考项目内部的动效包。
class PaletteScreen extends ConsumerStatefulWidget {
  const PaletteScreen({super.key});

  @override
  ConsumerState<PaletteScreen> createState() => _PaletteScreenState();
}

class _PaletteScreenState extends ConsumerState<PaletteScreen> {
  static const double _gap = 8;

  Brightness? _brightness;
  late List<ColorScheme> _seedSchemes;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final brightness = Theme.of(context).brightness;
    if (brightness == _brightness) {
      return;
    }
    _brightness = brightness;
    // 明暗两套配色要分开算：主题模式切换时整页会重建，靠亮度守卫只在
    // 真的切换时重算 9 套 fromSeed（每次进页面都算也行，但没必要）。
    _seedSchemes = <ColorScheme>[
      for (final palette in kAppPalettes)
        ColorScheme.fromSeed(
          seedColor: palette.color,
          brightness: brightness,
        ),
    ];
  }

  void _selectPalette(String id) {
    unawaited(ref.read(appSettingsProvider.notifier).setThemePalette(id));
  }

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    final currentId =
        ref.watch(appSettingsProvider).valueOrDefault.themePaletteId;
    final labelGrowth = math.max(
      0.0,
      MediaQuery.textScalerOf(context).scale(20) - 20,
    );
    return SettingsScaffold(
      title: l10n.appearancePalette,
      children: <Widget>[
        Padding(
          padding: const EdgeInsets.symmetric(horizontal: 16),
          child: LayoutBuilder(
            builder: (context, constraints) {
              final compact = constraints.maxWidth < 520;
              final columns = compact ? 3 : 5;
              final cell =
                  (constraints.maxWidth - _gap * (columns - 1)) / columns;
              final height = cell * 1.1 + labelGrowth;
              final cards = <Widget>[
                for (var i = 0; i < kAppPalettes.length; i++)
                  _SchemeCard(
                    label: paletteLabel(l10n, kAppPalettes[i].id),
                    scheme: _seedSchemes[i],
                    selected: kAppPalettes[i].id == currentId,
                    onTap: () => _selectPalette(kAppPalettes[i].id),
                  ),
              ];
              return Column(
                children: <Widget>[
                  for (var row = 0; row < cards.length; row += columns) ...[
                    if (row > 0) const SizedBox(height: _gap),
                    SizedBox(
                      height: height,
                      child: Row(
                        children: <Widget>[
                          for (var i = row; i < row + columns; i++) ...[
                            if (i > row) const SizedBox(width: _gap),
                            Expanded(
                              child: i < cards.length
                                  ? cards[i]
                                  : const SizedBox.shrink(),
                            ),
                          ],
                        ],
                      ),
                    ),
                  ],
                ],
              );
            },
          ),
        ),
      ],
    );
  }
}

class _SchemeCard extends StatefulWidget {
  const _SchemeCard({
    required this.label,
    required this.scheme,
    required this.selected,
    required this.onTap,
  });

  final String label;
  final ColorScheme scheme;
  final bool selected;
  final VoidCallback onTap;

  @override
  State<_SchemeCard> createState() => _SchemeCardState();
}

class _SchemeCardState extends State<_SchemeCard> {
  static const double _restRadius = 16;
  static const double _hoveredRadius = 20;
  static const double _activeRadius = 28;

  final _states = WidgetStatesController();
  double _interactionRadius = _restRadius;

  @override
  void initState() {
    super.initState();
    _states.addListener(_handleStates);
  }

  @override
  void dispose() {
    _states.dispose();
    super.dispose();
  }

  void _handleStates() {
    if (!mounted) {
      return;
    }
    final states = _states.value;
    final radius = states.contains(WidgetState.pressed) ||
            states.contains(WidgetState.focused)
        ? _activeRadius
        : states.contains(WidgetState.hovered)
            ? _hoveredRadius
            : _restRadius;
    if (radius != _interactionRadius) {
      setState(() => _interactionRadius = radius);
    }
  }

  Widget _block(Color color, {Widget? child}) {
    return Container(
      decoration: BoxDecoration(
        color: color,
        borderRadius: BorderRadius.circular(4),
      ),
      child: child ?? const SizedBox.expand(),
    );
  }

  @override
  Widget build(BuildContext context) {
    final scheme = widget.scheme;
    final primary = _block(
      scheme.primary,
      child: Stack(
        children: <Widget>[
          Positioned(
            left: 12,
            right: 12,
            bottom: 8,
            child: FittedBox(
              fit: BoxFit.scaleDown,
              alignment: Alignment.bottomLeft,
              child: Text(
                widget.label,
                style: Theme.of(context)
                    .textTheme
                    .titleSmall
                    ?.copyWith(color: scheme.onPrimary),
              ),
            ),
          ),
          Positioned(
            top: 8,
            right: 8,
            // 选中对勾带一点回弹弹出：easeOutBack 的过冲就是这里的"弹簧感"，
            // 取消选中时同样动画收回（TweenAnimationBuilder 目标为 0）。
            child: TweenAnimationBuilder<double>(
              tween: Tween<double>(end: widget.selected ? 1 : 0),
              duration: const Duration(milliseconds: 260),
              curve: Curves.easeOutBack,
              builder: (context, value, child) => Transform.scale(
                scale: value.clamp(0, 1.5).toDouble(),
                child: child,
              ),
              child: KizunaCookieIcon(
                icon: Icons.check_rounded,
                size: 32,
                iconSize: 20,
                color: scheme.onPrimary,
                iconColor: scheme.primary,
              ),
            ),
          ),
        ],
      ),
    );
    final accents = Row(
      children: <Widget>[
        Expanded(child: _block(scheme.primaryContainer)),
        const SizedBox(width: 2),
        Expanded(child: _block(scheme.tertiaryContainer)),
      ],
    );
    final double targetRadius = widget.selected
        ? _activeRadius
        : _interactionRadius;
    return Semantics(
      container: true,
      inMutuallyExclusiveGroup: true,
      checked: widget.selected,
      child: TweenAnimationBuilder<double>(
        tween: Tween<double>(end: targetRadius),
        duration: const Duration(milliseconds: 220),
        curve: Curves.easeOutCubic,
        builder: (context, radius, child) => Material(
          type: MaterialType.transparency,
          shape: RoundedRectangleBorder(
            borderRadius: BorderRadius.circular(
              radius.clamp(0, 32).toDouble(),
            ),
          ),
          clipBehavior: Clip.antiAlias,
          child: child,
        ),
        child: InkWell(
          onTap: widget.onTap,
          statesController: _states,
          overlayColor: WidgetStateProperty.resolveWith(
            (states) => scheme.onPrimary.withValues(
              alpha: states.contains(WidgetState.pressed) ||
                      states.contains(WidgetState.focused)
                  ? 0.1
                  : 0.08,
            ),
          ),
          child: Column(
            children: <Widget>[
              Expanded(flex: 2, child: primary),
              const SizedBox(height: 2),
              Expanded(child: accents),
            ],
          ),
        ),
      ),
    );
  }
}
