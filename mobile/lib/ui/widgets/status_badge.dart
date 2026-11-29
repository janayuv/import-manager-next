import 'package:flutter/material.dart';
import '../../constants/app_colors.dart';
import '../../constants/app_design_system.dart';

class StatusBadge extends StatelessWidget {
  final String status;

  const StatusBadge({super.key, required this.status});

  @override
  Widget build(BuildContext context) {
    final st = status.toLowerCase().trim();
    final isDark = Theme.of(context).brightness == Brightness.dark;
    final sem = AppSemanticColors.of(context);
    Color bg;
    Color fg;
    String label = status;

    switch (st) {
      case 'in-transit':
        fg = sem.info;
        bg = sem.infoBg;
        label = 'IN TRANSIT';
        break;
      case 'customs-clearance':
        fg = isDark ? AppColors.customsClearanceLight : AppColors.customsClearance;
        bg = fg.withAlpha(isDark ? 40 : 24);
        label = 'CUSTOMS CLEARANCE';
        break;
      case 'ready-dly':
      case 'ready-delivery':
        fg = sem.warning;
        bg = sem.warningBg;
        label = 'READY DELIVERY';
        break;
      case 'docs-rcvd':
      case 'docu-received':
        fg = sem.mutedText;
        bg = sem.mutedText.withAlpha(isDark ? 40 : 22);
        label = 'DOCS RECEIVED';
        break;
      case 'in-warehouse':
        fg = isDark ? Colors.tealAccent : const Color(0xFF0F766E);
        bg = fg.withAlpha(isDark ? 40 : 24);
        label = 'IN WAREHOUSE';
        break;
      case 'delivered':
      case 'completed':
        fg = sem.success;
        bg = sem.successBg;
        label = 'DELIVERED';
        break;
      case 'cancelled':
        fg = sem.danger;
        bg = sem.dangerBg;
        label = 'CANCELLED';
        break;
      case 'finalized':
        fg = sem.accentText;
        bg = fg.withAlpha(isDark ? 40 : 24);
        label = 'FINALIZED';
        break;
      case 'draft':
        fg = isDark ? Colors.orangeAccent : const Color(0xFFC2410C);
        bg = fg.withAlpha(isDark ? 40 : 24);
        label = 'DRAFT';
        break;
      default:
        fg = sem.mutedText;
        bg = sem.mutedText.withAlpha(isDark ? 40 : 22);
        label = status.toUpperCase();
    }

    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 4),
      decoration: BoxDecoration(
        color: bg,
        borderRadius: BorderRadius.circular(AppSpacing.badgeRadius),
        border: Border.all(color: fg.withAlpha(isDark ? 90 : 75), width: 0.8),
      ),
      child: Text(
        label,
        style: TextStyle(
          color: fg,
          fontSize: 10.5,
          fontWeight: FontWeight.w700,
          letterSpacing: 0.4,
        ),
      ),
    );
  }
}
