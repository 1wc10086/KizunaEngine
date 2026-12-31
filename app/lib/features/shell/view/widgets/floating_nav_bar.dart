import 'package:flutter/material.dart';
import 'package:m3e_core/m3e_core.dart'
    show M3EHorizontalFloatingToolbar, M3EFloatingToolbarDecoration,
        M3EFloatingToolbarDefaults;
import 'package:kizuna_engine/l10n/app_localizations.dart';

import '../../../../core/widgets/m3e_theme_bridge.dart';
import '../nav_destinations.dart';

const double _outerPadding = 8;

double floatingNavBarInset(BuildContext context) =>
    64 + _outerPadding * 2 + MediaQuery.paddingOf(context).bottom;

class FloatingBottomNavBar extends StatelessWidget {
  const FloatingBottomNavBar({
    super.key,
    required this.selectedIndex,
    required this.onSelected,
  });

  final int selectedIndex;
  final ValueChanged<int> onSelected;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    return SafeArea(
      top: false,
      child: Padding(
        padding: const EdgeInsets.fromLTRB(_outerPadding, 0, _outerPadding, _outerPadding),
        child: Align(
          alignment: Alignment.bottomCenter,
          heightFactor: 1,
          child: M3EThemeBridge(
            child: Builder(
              builder: (context) => M3EHorizontalFloatingToolbar(
                expanded: true,
                alignment: Alignment.bottomCenter,
                decoration: M3EFloatingToolbarDecoration(
                  colors: M3EFloatingToolbarDefaults.standardColors(context),
                ),
                content: Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    for (var i = 0; i < NavDestinations.items.length; i++)
                      _DestinationTile(
                        destination: NavDestinations.items[i],
                        label: NavDestinations.items[i].label(l10n),
                        selected: selectedIndex == i,
                        onTap: () => onSelected(i),
                      ),
                  ],
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

/// 与参考项目一致：选中项扩展为图标和文字的胶囊，其他项保持 48dp。
/// M3E 负责工具栏外壳，项宽动画仅在切换分栏时发生。
class _DestinationTile extends StatelessWidget {
  const _DestinationTile({
    required this.destination,
    required this.label,
    required this.selected,
    required this.onTap,
  });

  final NavDestination destination;
  final String label;
  final bool selected;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final foreground = selected ? scheme.onPrimaryContainer : scheme.onSurfaceVariant;
    final radius = BorderRadius.circular(24);
    return Semantics(
      button: true,
      selected: selected,
      label: label,
      child: AnimatedContainer(
        duration: const Duration(milliseconds: 220),
        curve: Curves.easeOutCubic,
        width: selected ? 104 : 48,
        height: 48,
        margin: const EdgeInsets.symmetric(horizontal: 2),
        decoration: BoxDecoration(
          color: selected ? scheme.primaryContainer : Colors.transparent,
          borderRadius: radius,
        ),
        child: Material(
          color: Colors.transparent,
          child: InkWell(
            borderRadius: radius,
            onTap: onTap,
            child: Center(
              child: Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Icon(selected ? destination.selectedIcon : destination.icon,
                    size: 22, color: foreground),
                  if (selected) ...[
                    const SizedBox(width: 6),
                    Flexible(
                      child: Text(
                        label,
                        maxLines: 1,
                        overflow: TextOverflow.clip,
                        style: Theme.of(context).textTheme.labelLarge?.copyWith(
                          color: foreground, fontWeight: FontWeight.w600,
                        ),
                      ),
                    ),
                  ],
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }
}
