import 'package:flutter/material.dart';
import 'package:kizuna_engine/core/layout/shell_chrome.dart';

/// 设置子页的统一外壳：标题栏 + 可滚动内容。
///
/// [children] 是页面的分组：每组传一个 `SettingsCardList(title: ...,
/// children: [...])`，按顺序往下排。分组留白、卡片圆角、按压过渡都由
/// 共享组件负责，页面本身只描述"哪些组、每组哪些行"。
class SettingsScaffold extends StatelessWidget {
  const SettingsScaffold({
    super.key,
    required this.title,
    required this.children,
  });

  final String title;
  final List<Widget> children;

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: Text(title)),
      body: ListView(
        // 底部留白 = 常规间距 + 悬浮导航栏遮挡的高度。这个页面既作为
        // shell 的"设置"tab，也被外观/游戏/语言等子页复用；后者不在 shell
        // 子树里，ShellChrome.bottomInsetOf 返回 0，不会多出空白。
        padding: EdgeInsets.fromLTRB(
          0,
          20,
          0,
          20 + ShellChrome.bottomInsetOf(context),
        ),
        children: <Widget>[
          for (final child in children)
            Padding(
              // 组与组之间留出比组内（2）明显更大的间距，分组一眼可辨。
              padding: const EdgeInsets.only(bottom: 8),
              child: child,
            ),
        ],
      ),
    );
  }
}
