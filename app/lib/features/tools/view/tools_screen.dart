import 'package:flutter/material.dart';
import 'package:go_router/go_router.dart';
import 'package:kizuna_engine/core/layout/shell_chrome.dart';
import 'package:kizuna_engine/l10n/app_localizations.dart';

import 'tool_card.dart';

/// 工具页：只保留翻译入口。
///
/// 需求：去掉工具界面的"处理文件"卡片，只保留翻译。文件处理（解包/转码）
/// 的 UI 曾经在这里；现在它属于内核的底层能力，由翻译流水线内部调用，
/// 不再作为独立工具暴露。
class ToolsScreen extends StatelessWidget {
  const ToolsScreen({super.key});

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    return Scaffold(
      appBar: AppBar(title: Text(l10n.toolsTitle)),
      body: ListView(
        // 悬浮导航栏盖住屏幕底部，列表末尾要留出这段高度，
        // 否则最后一个工具卡片永远滚不到玻璃栏上方。
        padding: EdgeInsets.fromLTRB(
          16,
          16,
          16,
          16 + ShellChrome.bottomInsetOf(context),
        ),
        children: <Widget>[
          ToolCard(
            icon: Icons.album_outlined,
            title: l10n.cdTitle,
            description: l10n.cdDescription,
            onTap: () => context.push("/cd-unpack"),
          ),
          const SizedBox(height: 12),
          ToolCard(
            icon: Icons.translate,
            title: l10n.translationTitle,
            description: l10n.toolsTranslationDesc,
            onTap: () => context.push('/translation'),
          ),
        ],
      ),
    );
  }
}
