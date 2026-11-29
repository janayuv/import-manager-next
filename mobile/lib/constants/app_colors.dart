import 'package:flutter/material.dart';

/// Core brand and semantic color tokens shared with the Desktop ERP palette.
class AppColors {
  // Brand / Theme
  static const Color primary = Color(0xFF2563EB); // Royal Blue (matches Desktop --primary)
  static const Color primaryLight = Color(0xFF60A5FA);
  static const Color primaryDark = Color(0xFF1D4ED8);
  static const Color accent = Color(0xFF0EA5E9); // Sky / Cyan

  // Dark Surfaces
  static const Color darkBackground = Color(0xFF0A0F1D);
  static const Color darkSurface = Color(0xFF111827);
  static const Color darkCard = Color(0xFF1E293B);
  static const Color darkCardElevated = Color(0xFF243247);
  static const Color darkBorder = Color(0xFF334155);
  static const Color darkMutedText = Color(0xFF94A3B8);

  // Light Surfaces
  static const Color lightBackground = Color(0xFFF8FAFC);
  static const Color lightSurface = Color(0xFFFFFFFF);
  static const Color lightCard = Color(0xFFFFFFFF);
  static const Color lightCardElevated = Color(0xFFF1F5F9);
  static const Color lightBorder = Color(0xFFE2E8F0);
  static const Color lightMutedText = Color(0xFF475569); // Slate 600 for WCAG AA contrast on white

  // Status Colors
  static const Color inTransit = Color(0xFF0284C7); // Cyan / Sky 600 (light-readable)
  static const Color inTransitLight = Color(0xFF38BDF8);
  static const Color customsClearance = Color(0xFF9333EA); // Purple 600
  static const Color customsClearanceLight = Color(0xFFA855F7);
  static const Color readyDelivery = Color(0xFFB45309); // Amber 700 (high contrast on light)
  static const Color readyDeliveryLight = Color(0xFFEAB308);
  static const Color delivered = Color(0xFF059669); // Emerald 600
  static const Color deliveredLight = Color(0xFF10B981);
  static const Color delayed = Color(0xFFDC2626); // Red 600
  static const Color delayedLight = Color(0xFFEF4444);
  static const Color docsReceived = Color(0xFF64748B); // Slate 500
  static const Color frozen = Color(0xFF0284C7);

  // Duty and Finance
  static const Color bcdColor = Color(0xFF3B82F6);
  static const Color swsColor = Color(0xFF8B5CF6);
  static const Color igstColor = Color(0xFFEC4899);
  static const Color ldcBadge = Color(0xFF059669);
  static const Color totalDuty = Color(0xFFD97706);
}
