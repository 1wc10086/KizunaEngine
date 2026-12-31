import 'package:kizuna_engine/l10n/app_localizations.dart';

String _controlLabel(AppLocalizations l10n, String key) => switch (key) {
      "Display" => l10n.siglusConfigDisplay,
      "Volume" => l10n.siglusConfigVolume,
      "Message" => l10n.siglusConfigMessage,
      "Auto Mode" => l10n.siglusConfigAutoMode,
      "Font" => l10n.siglusConfigFont,
      "Other" => l10n.siglusConfigOther,
      "Fullscreen" => l10n.siglusConfigFullscreen,
      "Scale %" => l10n.siglusConfigScale,
      "Playback" => l10n.siglusConfigPlayback,
      "Message speed" => l10n.siglusConfigMessageSpeed,
      "Instant" => l10n.siglusConfigInstant,
      "Character wait (ms)" => l10n.siglusConfigCharacterWait,
      "Minimum wait (ms)" => l10n.siglusConfigMinimumWait,
      "Bold" => l10n.siglusConfigBold,
      "Decoration" => l10n.siglusConfigDecoration,
      "Fade" => l10n.siglusConfigFade,
      "Voice mode" => l10n.siglusConfigVoiceMode,
      "Normal" => l10n.siglusConfigNormal,
      "Auto" => l10n.siglusConfigAuto,
      "Replay" => l10n.siglusConfigReplay,
      "Rate %" => l10n.siglusConfigRate,
      "Voice" => l10n.siglusConfigVoice,
      "Previous" => l10n.siglusConfigPrevious,
      "Next" => l10n.siglusConfigNext,
      "Movie volume" => l10n.siglusConfigMovieVolume,
      "Wheel advances message" => l10n.siglusConfigWheelAdvancesMessage,
      "Skip unread" => l10n.siglusConfigSkipUnread,
      "Auto-hide cursor" => l10n.siglusConfigAutoHideCursor,
      "Disable transitions" => l10n.siglusConfigDisableTransitions,
      "Disable window animation" => l10n.siglusConfigDisableWindowAnimation,
      "Save/load confirmation" => l10n.siglusConfigSaveLoadConfirmation,
      "FILTER" => l10n.siglusConfigFilter,
      "BGM FADE" => l10n.siglusConfigBgmFade,
      "VOICE MODE" => l10n.siglusConfigVoiceMode,
      "JITAN" => l10n.siglusConfigJitan,
      "CHARACTER VOICE" => l10n.siglusConfigCharacterVoice,
      "MOVIE" => l10n.siglusConfigMovie,
      "ON" => l10n.siglusConfigOn,
      "OFF" => l10n.siglusConfigOff,
      "ALL" => l10n.siglusConfigAll,
      "Hide message" => l10n.siglusConfigHideMessage,
      "Show message" => l10n.siglusConfigShowMessage,
      "Return to title" => l10n.siglusConfigReturnToTitle,
      "Quit" => l10n.siglusConfigQuit,
      'Back' => l10n.commonBack,
      _ => key,
    };

String siglusConfigTitle(AppLocalizations l10n, String title) {
  if (title == 'CONFIG') return l10n.siglusSettingsTitle;
  if (!title.startsWith('CONFIG - ')) return title;
  final category = title.substring('CONFIG - '.length);
  return _controlLabel(l10n, switch (category) {
    'MESSAGE' => 'Message',
    'DISPLAY' => 'Display',
    'VOLUME' => 'Volume',
    'AUTO MODE' => 'Auto Mode',
    'FONT' => 'Font',
    'OTHER' => 'Other',
    _ => category,
  });
}

String siglusConfigButton(AppLocalizations l10n, String label) {
  final parts = label.split(' / ');
  if (parts.length < 2) {
    return _controlLabel(l10n, label);
  }
  final control = parts.last;
  // Settings values travel with their labels. Retain the current numeric
  // value and translate the control name and boolean state independently.
  final state = RegExp(r'^(.*) \((ON|OFF|-?\d+)\)$').firstMatch(control);
  if (state != null) {
    return '${_settingName(l10n, state[1]!)} (${_controlLabel(l10n, state[2]!)})';
  }
  return _settingName(l10n, control);
}

String _settingName(AppLocalizations l10n, String control) {
  if (control.startsWith('Voice ')) {
    return '${l10n.siglusConfigVoice} ${control.substring(6)}';
  }
  return _controlLabel(l10n, control);
}

String siglusSystemMenuButton(AppLocalizations l10n, String key, String label) =>
    switch (key) {
      'save' => l10n.playerSave,
      'load' => l10n.playerLoad,
      'config' => l10n.siglusSettingsTitle,
      'backlog' => l10n.playerBacklog,
      'hide_msg' when label == 'メッセージを表示' => l10n.siglusConfigShowMessage,
      'hide_msg' => l10n.siglusConfigHideMessage,
      'return_to_title' => l10n.siglusConfigReturnToTitle,
      'quit' => l10n.siglusConfigQuit,
      'close' => l10n.commonClose,
      _ => label,
    };
