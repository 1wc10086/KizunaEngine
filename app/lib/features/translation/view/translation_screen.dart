import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kizuna_engine/l10n/app_localizations.dart';

import '../../../core/widgets/kizuna_cookie_icon.dart';
import '../viewmodel/translation_notifier.dart';
import 'tab/config_tab.dart';
import 'tab/console_tab.dart';
import 'tab/presets_tab.dart';
import 'translation_labels.dart';
import 'translation_tabs.dart';

class TranslationScreen extends ConsumerStatefulWidget {
  const TranslationScreen({super.key});

  @override
  ConsumerState<TranslationScreen> createState() => _TranslationScreenState();
}

class _TranslationScreenState extends ConsumerState<TranslationScreen>
    with TickerProviderStateMixin {
  late TabController _tabs;
  bool? _reducedMotion;
  final _selected = ValueNotifier(0);

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) unawaited(ref.read(translationProvider.notifier).ensureLoaded());
    });
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final reducedMotion = MediaQuery.disableAnimationsOf(context);
    if (_reducedMotion == reducedMotion) return;
    if (_reducedMotion != null) _tabs.dispose();
    _reducedMotion = reducedMotion;
    _tabs = TabController(
      length: TranslationTab.values.length,
      vsync: this,
      initialIndex: _selected.value,
      animationDuration: reducedMotion ? Duration.zero : null,
    )
      ..addListener(_syncSelection)
      ..animation!.addListener(_syncSelection);
  }

  void _syncSelection() {
    // A tap selects immediately; a swipe changes weight when the next page is
    // dominant. The pill itself is animated by TabBar, as in Kazumi's library.
    _selected.value = _tabs.indexIsChanging
        ? _tabs.index
        : _tabs.animation!.value.round().clamp(0, _tabs.length - 1).toInt();
  }

  @override
  void dispose() {
    _tabs.dispose();
    _selected.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    final theme = Theme.of(context);
    final colors = theme.colorScheme;
    final labelStyle = theme.textTheme.titleSmall?.copyWith(fontWeight: FontWeight.w500);
    ref.listen(translationProvider.select((state) => state.error), (previous, next) {
      if (next.isEmpty || next == previous) return;
      ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(translationErrorText(l10n, next))));
      ref.read(translationProvider.notifier).clearError();
    });

    return Scaffold(
      appBar: AppBar(
        title: Text(l10n.translationTitle),
        bottom: TabBar(
          controller: _tabs,
          isScrollable: true,
          tabAlignment: TabAlignment.start,
          dividerHeight: 0,
          indicatorSize: TabBarIndicatorSize.tab,
          indicatorPadding: const EdgeInsets.symmetric(horizontal: 2),
          indicator: BoxDecoration(color: colors.primary, borderRadius: BorderRadius.circular(24)),
          indicatorAnimation: _reducedMotion! ? TabIndicatorAnimation.linear : TabIndicatorAnimation.elastic,
          labelColor: colors.onPrimary,
          unselectedLabelColor: colors.onSurfaceVariant,
          labelStyle: labelStyle,
          unselectedLabelStyle: labelStyle,
          labelPadding: const EdgeInsets.symmetric(horizontal: 2),
          splashFactory: NoSplash.splashFactory,
          overlayColor: WidgetStateProperty.resolveWith((states) => states.contains(WidgetState.focused)
              ? colors.onSurface.withValues(alpha: 0.08)
              : Colors.transparent),
          tabs: [
            for (final tab in TranslationTab.values)
              Tab(
                height: 48,
                child: ConstrainedBox(
                  constraints: const BoxConstraints(minWidth: 64),
                  child: Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 16),
                    child: ValueListenableBuilder<int>(
                      valueListenable: _selected,
                      builder: (context, selected, _) => Text(
                        tab.label(l10n),
                        textAlign: TextAlign.center,
                        style: selected == tab.index ? const TextStyle(fontWeight: FontWeight.w700) : null,
                      ),
                    ),
                  ),
                ),
              ),
          ],
        ),
      ),
      body: TabBarView(controller: _tabs, children: const [ConsoleTab(), ConfigTab(), PresetsTab()]),
    );
  }
}

class TranslationEmptyHint extends StatelessWidget {
  const TranslationEmptyHint({super.key, required this.icon, required this.text});

  final IconData icon;
  final String text;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Center(
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 32, vertical: 48),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            KizunaCookieIcon(icon: icon, size: 88, iconSize: 38),
            const SizedBox(height: 16),
            Text(
              text,
              textAlign: TextAlign.center,
              style: theme.textTheme.titleMedium?.copyWith(color: theme.colorScheme.onSurfaceVariant),
            ),
          ],
        ),
      ),
    );
  }
}

const double kCardGap = 14;
