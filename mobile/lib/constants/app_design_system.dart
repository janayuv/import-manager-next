import 'package:flutter/material.dart';
import 'app_colors.dart';

/// Unified 4dp/8dp spacing, border radius, icon sizing, and responsive breakpoints.
class AppSpacing {
  static const double xxs = 2.0;
  static const double xs = 4.0;
  static const double sm = 8.0;
  static const double md = 12.0;
  static const double lg = 16.0;
  static const double xl = 24.0;
  static const double xxl = 32.0;

  static const double cardRadius = 14.0;
  static const double controlRadius = 12.0;
  static const double badgeRadius = 6.0;

  static const EdgeInsets pagePadding = EdgeInsets.symmetric(horizontal: lg, vertical: md);
  static const EdgeInsets cardPadding = EdgeInsets.all(16.0);
}

class AppIconSizes {
  static const double xs = 14.0;
  static const double sm = 16.0;
  static const double md = 20.0;
  static const double lg = 22.0;
  static const double emptyState = 48.0;
}

class AppBreakpoints {
  static const double tablet = 640.0;
  static const double desktop = 1024.0;
}

/// ThemeExtension providing brightness-aware semantic tokens across all mobile screens.
@immutable
class AppSemanticColors extends ThemeExtension<AppSemanticColors> {
  final Color cardBackground;
  final Color elevatedSurface;
  final Color border;
  final Color mutedText;
  final Color subtleText;
  final Color divider;
  final Color success;
  final Color successBg;
  final Color warning;
  final Color warningBg;
  final Color info;
  final Color infoBg;
  final Color danger;
  final Color dangerBg;
  final Color accentText;

  const AppSemanticColors({
    required this.cardBackground,
    required this.elevatedSurface,
    required this.border,
    required this.mutedText,
    required this.subtleText,
    required this.divider,
    required this.success,
    required this.successBg,
    required this.warning,
    required this.warningBg,
    required this.info,
    required this.infoBg,
    required this.danger,
    required this.dangerBg,
    required this.accentText,
  });

  static const dark = AppSemanticColors(
    cardBackground: AppColors.darkCard,
    elevatedSurface: AppColors.darkSurface,
    border: AppColors.darkBorder,
    mutedText: AppColors.darkMutedText,
    subtleText: Color(0xFF64748B),
    divider: AppColors.darkBorder,
    success: AppColors.deliveredLight,
    successBg: Color(0x2210B981),
    warning: AppColors.readyDeliveryLight,
    warningBg: Color(0x24EAB308),
    info: AppColors.inTransitLight,
    infoBg: Color(0x2438BDF8),
    danger: AppColors.delayedLight,
    dangerBg: Color(0x26EF4444),
    accentText: AppColors.primaryLight,
  );

  static const light = AppSemanticColors(
    cardBackground: AppColors.lightCard,
    elevatedSurface: AppColors.lightCardElevated,
    border: AppColors.lightBorder,
    mutedText: AppColors.lightMutedText,
    subtleText: Color(0xFF64748B),
    divider: AppColors.lightBorder,
    success: AppColors.delivered,
    successBg: Color(0x18059669),
    warning: AppColors.readyDelivery,
    warningBg: Color(0x1AB45309),
    info: AppColors.inTransit,
    infoBg: Color(0x180284C7),
    danger: AppColors.delayed,
    dangerBg: Color(0x18DC2626),
    accentText: AppColors.primary,
  );

  static AppSemanticColors of(BuildContext context) {
    final ext = Theme.of(context).extension<AppSemanticColors>();
    if (ext != null) return ext;
    return Theme.of(context).brightness == Brightness.dark ? dark : light;
  }

  @override
  AppSemanticColors copyWith({
    Color? cardBackground,
    Color? elevatedSurface,
    Color? border,
    Color? mutedText,
    Color? subtleText,
    Color? divider,
    Color? success,
    Color? successBg,
    Color? warning,
    Color? warningBg,
    Color? info,
    Color? infoBg,
    Color? danger,
    Color? dangerBg,
    Color? accentText,
  }) {
    return AppSemanticColors(
      cardBackground: cardBackground ?? this.cardBackground,
      elevatedSurface: elevatedSurface ?? this.elevatedSurface,
      border: border ?? this.border,
      mutedText: mutedText ?? this.mutedText,
      subtleText: subtleText ?? this.subtleText,
      divider: divider ?? this.divider,
      success: success ?? this.success,
      successBg: successBg ?? this.successBg,
      warning: warning ?? this.warning,
      warningBg: warningBg ?? this.warningBg,
      info: info ?? this.info,
      infoBg: infoBg ?? this.infoBg,
      danger: danger ?? this.danger,
      dangerBg: dangerBg ?? this.dangerBg,
      accentText: accentText ?? this.accentText,
    );
  }

  @override
  AppSemanticColors lerp(ThemeExtension<AppSemanticColors>? other, double t) {
    if (other is! AppSemanticColors) return this;
    return AppSemanticColors(
      cardBackground: Color.lerp(cardBackground, other.cardBackground, t)!,
      elevatedSurface: Color.lerp(elevatedSurface, other.elevatedSurface, t)!,
      border: Color.lerp(border, other.border, t)!,
      mutedText: Color.lerp(mutedText, other.mutedText, t)!,
      subtleText: Color.lerp(subtleText, other.subtleText, t)!,
      divider: Color.lerp(divider, other.divider, t)!,
      success: Color.lerp(success, other.success, t)!,
      successBg: Color.lerp(successBg, other.successBg, t)!,
      warning: Color.lerp(warning, other.warning, t)!,
      warningBg: Color.lerp(warningBg, other.warningBg, t)!,
      info: Color.lerp(info, other.info, t)!,
      infoBg: Color.lerp(infoBg, other.infoBg, t)!,
      danger: Color.lerp(danger, other.danger, t)!,
      dangerBg: Color.lerp(dangerBg, other.dangerBg, t)!,
      accentText: Color.lerp(accentText, other.accentText, t)!,
    );
  }
}
