import 'dart:math' as math;

/// 最近游玩过的一部游戏（快照）。
///
/// 只存"从最近列表重新打开游戏"需要的字段：目录是唯一身份，
/// 名字/封面/品牌是打开那一刻的快照——游戏库还没扫完（或该游戏已被
/// 移出根目录）时列表仍能显示名字；能与库条目对上时，库条目优先，
/// 快照只作兜底（见 library_notifier 的 recentGameEntriesProvider）。
class RecentGame {
  final String directory;
  final String name;
  final String coverPath;
  final String brandId;
  final String brandName;
  final List<String> extraDirs;
  final int lastOpenedAtMs;

  const RecentGame({
    required this.directory,
    this.name = '',
    this.coverPath = '',
    this.brandId = '',
    this.brandName = '',
    this.extraDirs = const <String>[],
    required this.lastOpenedAtMs,
  });

  DateTime get lastOpenedAt =>
      DateTime.fromMillisecondsSinceEpoch(lastOpenedAtMs);

  Map<String, Object?> toJson() => <String, Object?>{
        'directory': directory,
        'name': name,
        'coverPath': coverPath,
        'brandId': brandId,
        'brandName': brandName,
        'extraDirs': extraDirs,
        'lastOpenedAtMs': lastOpenedAtMs,
      };

  factory RecentGame.fromJson(Map<String, Object?> json) {
    String text(String key) => json[key] is String ? json[key]! as String : '';
    final opened = json['lastOpenedAtMs'];
    return RecentGame(
      directory: text('directory'),
      name: text('name'),
      coverPath: text('coverPath'),
      brandId: text('brandId'),
      brandName: text('brandName'),
      extraDirs: json['extraDirs'] is List
          ? (json['extraDirs'] as List).whereType<String>().toList()
          : const <String>[],
      lastOpenedAtMs: opened is num ? opened.toInt() : 0,
    );
  }
}

/// 本地使用统计（只存本机，永不上传——见使用统计页的信息弹窗）。
///
/// 和 AppSettings 分开一个文件（usage_stats.json）：两份数据的写入方
/// 完全不同（设置页改主题 vs 每次启动/打开游戏各记一笔），塞进同一个
/// settings.json 会让每次打开游戏都重写整份设置文件，还可能与设置页
/// 的并发写互相覆盖。分开存后各自串行写、互不干扰。
class UsageStats {
  final int appOpenCount;
  final int gameOpenCount;

  /// 活跃过的本地日期（yyyy-MM-dd），升序去重。
  ///
  /// 持续活动（连续天数）只能从日期集合算：只存"当前连续天数"的话，
  /// 隔一天打开一次就会把历史清零重来，而且跳过一天再补也补不回来。
  final List<String> activeDays;

  /// 按最后打开时间倒序（最多 [_maxRecentGames] 部）。
  final List<RecentGame> recentGames;

  const UsageStats({
    this.appOpenCount = 0,
    this.gameOpenCount = 0,
    this.activeDays = const <String>[],
    this.recentGames = const <RecentGame>[],
  });

  static const int _maxRecentGames = 20;
  static const int _maxActiveDays = 400;

  DateTime? get lastGameOpenedAt =>
      recentGames.isEmpty ? null : recentGames.first.lastOpenedAt;

  /// 本地日期键。用年月日拼而不是 epoch 天数：跨时区/夏令时变化时
  /// "同一天"按本地日历走，与界面显示的日期一致。
  static String dayKey(DateTime time) =>
      '${time.year.toString().padLeft(4, '0')}-'
      '${time.month.toString().padLeft(2, '0')}-'
      '${time.day.toString().padLeft(2, '0')}';

  List<String> _withDay(DateTime now) {
    final key = dayKey(now);
    if (activeDays.contains(key)) {
      return activeDays;
    }
    final days = <String>[...activeDays, key]..sort();
    // 只留最近 400 天：连续天数不可能超过这个窗口，再老的历史没有展示价值。
    return days.length > _maxActiveDays
        ? days.sublist(days.length - _maxActiveDays)
        : days;
  }

  UsageStats recordAppOpen(DateTime now) {
    return UsageStats(
      appOpenCount: appOpenCount + 1,
      gameOpenCount: gameOpenCount,
      activeDays: _withDay(now),
      recentGames: recentGames,
    );
  }

  UsageStats recordGameOpen({
    required String directory,
    required String name,
    required String coverPath,
    required String brandId,
    required String brandName,
    required List<String> extraDirs,
    required DateTime now,
  }) {
    if (directory.isEmpty) {
      return this;
    }
    final updated = RecentGame(
      directory: directory,
      name: name,
      coverPath: coverPath,
      brandId: brandId,
      brandName: brandName,
      extraDirs: List<String>.unmodifiable(extraDirs),
      lastOpenedAtMs: now.millisecondsSinceEpoch,
    );
    final games = recentGames
        .where((game) => game.directory != directory)
        .toList()
      ..insert(0, updated);
    games.sort(
      (a, b) => b.lastOpenedAtMs.compareTo(a.lastOpenedAtMs),
    );
    return UsageStats(
      appOpenCount: appOpenCount,
      gameOpenCount: gameOpenCount + 1,
      // 打开游戏必然意味着应用今天被用过：深链接冷启动时应用打开计数
      // 已在启动流程里记过，但同一进程里跨天游玩靠这一笔补上当天日期。
      activeDays: _withDay(now),
      recentGames: List<RecentGame>.unmodifiable(
        games.take(_maxRecentGames),
      ),
    );
  }

  /// 持续活动天数：从今天（今天没打开则从昨天）往回数连续活跃日期。
  ///
  /// 今天还没打开时从昨天起数，是因为"昨天还在、今天还没来得及打开"
  /// 不该显示成 0 天——用户点进统计页那一刻起，今天其实就已经是活跃日
  /// （recordAppOpen 已在启动时记过），这个回退只是兼容旧数据。
  int activityStreak(DateTime now) {
    if (activeDays.isEmpty) {
      return 0;
    }
    final days = activeDays.toSet();
    bool has(DateTime day) => days.contains(dayKey(day));
    var cursor = DateTime(now.year, now.month, now.day);
    if (!has(cursor)) {
      cursor = DateTime(now.year, now.month, now.day - 1);
      if (!has(cursor)) {
        return 0;
      }
    }
    var streak = 0;
    while (has(cursor)) {
      streak++;
      cursor = DateTime(cursor.year, cursor.month, cursor.day - 1);
    }
    return streak;
  }

  Map<String, Object?> toJson() => <String, Object?>{
        'appOpenCount': appOpenCount,
        'gameOpenCount': gameOpenCount,
        'activeDays': activeDays,
        'recentGames': recentGames.map((game) => game.toJson()).toList(),
      };

  factory UsageStats.fromJson(Map<String, Object?> json) {
    int count(String key) {
      final value = json[key];
      return value is num ? math.max(0, value.toInt()) : 0;
    }

    final rawGames = json['recentGames'];
    final games = <RecentGame>[
      if (rawGames is List)
        for (final item in rawGames)
          if (item is Map)
            RecentGame.fromJson(
              item.map((key, value) => MapEntry('$key', value)),
            ),
    ]
      ..removeWhere((game) => game.directory.isEmpty)
      ..sort((a, b) => b.lastOpenedAtMs.compareTo(a.lastOpenedAtMs));
    return UsageStats(
      appOpenCount: count('appOpenCount'),
      gameOpenCount: count('gameOpenCount'),
      activeDays: json['activeDays'] is List
          ? (json['activeDays'] as List).whereType<String>().toList()
          : const <String>[],
      recentGames: List<RecentGame>.unmodifiable(
        games.take(_maxRecentGames),
      ),
    );
  }
}
