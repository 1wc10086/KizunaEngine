import 'package:flutter/material.dart';
import 'package:m3e_core/m3e_core.dart';

import '../../../../core/widgets/m3e_theme_bridge.dart';

/// M3E 组件的统一主题作用域。
///
/// m3e_core 读的是 `material_ui` 的 Theme（Flutter 3.47 起 material 拆包），
/// 应用其余部分仍在 `flutter/material` 上，所以每次用 M3E 组件都要局部包
/// 一层 [M3EThemeBridge]。包成这个小组件是为了避免每个调用点都写一遍。
class M3EScope extends StatelessWidget {
  const M3EScope({super.key, required this.child});

  final Widget child;

  @override
  Widget build(BuildContext context) => M3EThemeBridge(child: child);
}

/// M3E 的"下拉/菜单"风格参数：Reveal Animation 用 Dropdown。
///
/// 需求里点名的样式：M3E Menus + drop-down reveal animation（菜单从上往下
/// 摊开），而不是默认的 popup 缩放。这里集中成常量，避免各处调参不一致。
const M3EMenuStyle kKizunaMenuStyle = M3EMenuStyle(
  animationStyle: M3EMenuAnimationStyle.dropdown,
  position: M3EMenuPosition.under,
);

/// 一个「⋮」按钮 + M3E 菜单。
///
/// 用它替代 FlClash 里那套 CommonPopupBox：视觉上是同一个东西（点卡片右上
/// 角的 icon 弹出菜单），但菜单条目由 M3E 渲染（弹簧动画、魔法三角防误触）。
///
/// [items] 是 `(label, icon, onPressed, danger)` 的列表；`danger` 用
/// error 色标记删除项。
class M3EOverflowMenu extends StatelessWidget {
  const M3EOverflowMenu({
    super.key,
    required this.items,
    this.enabled = true,
    this.icon = Icons.more_vert,
    this.tooltip,
  });

  final List<M3EMenuAction> items;
  final bool enabled;
  final IconData icon;
  final String? tooltip;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    return M3EScope(
      child: M3EMenuAnchor(
        style: kKizunaMenuStyle,
        menuChildren: <Widget>[
          for (final item in items)
            M3EMenuItemButton(
              onPressed: item.onPressed,
              leadingIcon: Icon(item.icon),
              itemStyle: M3EMenuItemStyle(
                foregroundColor:
                    item.danger ? scheme.error : scheme.onSurface,
                leadingIconColor:
                    item.danger ? scheme.error : scheme.onSurfaceVariant,
              ),
              child: Text(item.label),
            ),
        ],
        builder: (context, controller, _) {
          return IconButton(
            tooltip: tooltip,
            onPressed: enabled ? () => controller.toggle() : null,
            icon: Icon(icon),
          );
        },
      ),
    );
  }
}

/// 菜单项的数据。
class M3EMenuAction {
  final String label;
  final IconData icon;
  final VoidCallback onPressed;
  final bool danger;

  const M3EMenuAction({
    required this.label,
    required this.icon,
    required this.onPressed,
    this.danger = false,
  });
}

/// M3E 风格对话框外壳（标题 + 内容 + 两个 M3E 按钮）。
///
/// 需求：弹窗的确认/取消用 m3e_core 的 M3E Buttons。这里统一封装，
/// 保证所有弹窗的按钮排版、间距、配色一致。
class M3EDialogScaffold extends StatelessWidget {
  const M3EDialogScaffold({
    super.key,
    required this.title,
    required this.content,
    required this.confirmLabel,
    required this.cancelLabel,
    this.onConfirm,
    this.onCancel,
    this.confirmEnabled = true,
    this.danger = false,
  });

  final String title;
  final Widget content;
  final String confirmLabel;
  final String cancelLabel;
  final VoidCallback? onConfirm;
  final VoidCallback? onCancel;
  final bool confirmEnabled;
  final bool danger;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    return AlertDialog(
      title: Text(title),
      content: SingleChildScrollView(child: content),
      actionsPadding: const EdgeInsets.fromLTRB(16, 0, 16, 16),
      actions: <Widget>[
        M3EScope(
          child: Row(
            mainAxisAlignment: MainAxisAlignment.end,
            children: <Widget>[
              M3ETextButton(
                onPressed: onCancel ?? () => Navigator.of(context).pop(),
                child: Text(cancelLabel),
              ),
              const SizedBox(width: 8),
              M3EFilledButton(
                onPressed: confirmEnabled ? onConfirm : null,
                decoration: danger
                    ? M3EButtonDecoration(
                        backgroundColor: WidgetStatePropertyAll<Color?>(scheme.error),
                        foregroundColor: WidgetStatePropertyAll<Color?>(scheme.onError),
                      )
                    : null,
                child: Text(confirmLabel),
              ),
            ],
          ),
        ),
      ],
    );
  }
}

/// M3E 下拉选择器。
///
/// `singleSelect: true` 是这里唯一的用法：接口类型/剧本格式/翻译档位都是
/// "四选一、三选一"。
///
/// 两个必须注意的点：
///  1. **items 的 list 身份要稳定**。`M3EDropdownMenu.didUpdateWidget` 用
///     `widget.items != oldWidget.items` 判断是否要重灌 controller，而
///     `setItems` 会同步触发一次 `onSelectionChanged`。如果我们每次 build
///     都新建 list，回调 → setState → 重建 → 新 list → 再回调……就会无限
///     循环。所以本组件是 StatefulWidget，把转换好的 `M3EDropdownItem`
///     缓存在 `_items` 里，只在 [items] 内容真正变化时才重建。
///  2. **回调里过滤"未变化"的选择**。用户点已选中项、或 controller 重灌时
///     都会回调，直接 setState 会把上层语义（例如"选择即关闭弹窗"）弄错。
class M3ESelectField<T> extends StatefulWidget {
  const M3ESelectField({
    super.key,
    required this.items,
    required this.value,
    required this.onChanged,
    required this.hintText,
    this.enabled = true,
  });

  final List<({T value, String label})> items;
  final T? value;
  final ValueChanged<T>? onChanged;
  final String hintText;
  final bool enabled;

  @override
  State<M3ESelectField<T>> createState() => _M3ESelectFieldState<T>();
}

class _M3ESelectFieldState<T> extends State<M3ESelectField<T>> {
  // 不能用 const <M3EDropdownItem<T>>[]（类型变量不能出现在 const 里），
  // 用普通空列表初始化。
  List<M3EDropdownItem<T>> _items = <M3EDropdownItem<T>>[];
  List<({T value, String label})>? _source;

  void _rebuildItems() {
    _source = widget.items;
    _items = <M3EDropdownItem<T>>[
      for (final item in widget.items)
        M3EDropdownItem<T>(
          label: item.label,
          value: item.value,
          selected: item.value == widget.value,
        ),
    ];
  }

  @override
  void initState() {
    super.initState();
    _rebuildItems();
  }

  @override
  void didUpdateWidget(covariant M3ESelectField<T> oldWidget) {
    super.didUpdateWidget(oldWidget);
    // 只有源数据或当前值变了才重建：否则保持同一个 list 身份，
    // 避免 m3e 的 setItems 触发无意义回调。
    if (!_sameSource(oldWidget.items, widget.items) ||
        oldWidget.value != widget.value) {
      _rebuildItems();
    }
  }

  bool _sameSource(
    List<({T value, String label})> a,
    List<({T value, String label})> b,
  ) {
    if (a.length != b.length) {
      return false;
    }
    for (var i = 0; i < a.length; i++) {
      if (a[i].value != b[i].value || a[i].label != b[i].label) {
        return false;
      }
    }
    return true;
  }

  @override
  Widget build(BuildContext context) {
    return M3EScope(
      child: M3EDropdownMenu<T>(
        items: _items,
        singleSelect: true,
        enabled: widget.enabled,
        fieldStyle: M3EDropdownFieldStyle(hintText: widget.hintText),
        onSelectionChanged: (selected) {
          if (selected.isEmpty) {
            return;
          }
          final next = selected.first.value;
          if (next == widget.value) {
            return;
          }
          widget.onChanged?.call(next);
        },
      ),
    );
  }
}
