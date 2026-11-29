import 'package:flutter/material.dart';
import '../../constants/app_colors.dart';
import '../../constants/app_design_system.dart';
import '../../models/item_part.dart';

class PartDutyCard extends StatelessWidget {
  final ItemPart item;
  final VoidCallback? onTap;

  const PartDutyCard({
    super.key,
    required this.item,
    this.onTap,
  });

  @override
  Widget build(BuildContext context) {
    final sem = AppSemanticColors.of(context);
    final textTheme = Theme.of(context).textTheme;
    final effectiveDuty = item.effectiveDutyRatePercent;

    return Card(
      child: InkWell(
        onTap: onTap,
        borderRadius: BorderRadius.circular(AppSpacing.cardRadius),
        child: Padding(
          padding: AppSpacing.cardPadding,
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Row(
                mainAxisAlignment: MainAxisAlignment.spaceBetween,
                children: [
                  Expanded(
                    child: Text(
                      item.partNumber,
                      style: textTheme.titleMedium?.copyWith(fontWeight: FontWeight.w700),
                    ),
                  ),
                  Container(
                    padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
                    decoration: BoxDecoration(
                      color: sem.infoBg,
                      borderRadius: BorderRadius.circular(AppSpacing.badgeRadius),
                      border: Border.all(color: AppColors.accent.withAlpha(90), width: 0.8),
                    ),
                    child: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        const Icon(Icons.tag, size: 12, color: AppColors.accent),
                        const SizedBox(width: AppSpacing.xs),
                        Text(
                          item.hsnCode.isNotEmpty ? item.hsnCode : 'No HS Code',
                          style: const TextStyle(
                            color: AppColors.accent,
                            fontSize: 12,
                            fontWeight: FontWeight.w700,
                            fontFamily: 'monospace',
                          ),
                        ),
                      ],
                    ),
                  ),
                ],
              ),
              const SizedBox(height: 6),
              Text(
                item.itemDescription,
                maxLines: 2,
                overflow: TextOverflow.ellipsis,
                style: textTheme.bodyMedium?.copyWith(
                  color: sem.mutedText,
                  height: 1.3,
                ),
              ),
              const SizedBox(height: AppSpacing.md),
              Container(
                padding: const EdgeInsets.all(10),
                decoration: BoxDecoration(
                  color: sem.elevatedSurface,
                  borderRadius: BorderRadius.circular(10),
                ),
                child: Column(
                  children: [
                    Row(
                      mainAxisAlignment: MainAxisAlignment.spaceAround,
                      children: [
                        _buildDutyPill('BCD', '${item.bcd}%', AppColors.bcdColor),
                        _buildDutyPill('SWS', '${item.sws}%', AppColors.swsColor),
                        _buildDutyPill('IGST', '${item.igst}%', AppColors.igstColor),
                        _buildDutyPill('Effective', '${effectiveDuty.toStringAsFixed(2)}%', AppColors.totalDuty, isBold: true),
                      ],
                    ),
                  ],
                ),
              ),
              const SizedBox(height: AppSpacing.md),
              Row(
                mainAxisAlignment: MainAxisAlignment.spaceBetween,
                children: [
                  Expanded(
                    child: Row(
                      children: [
                        Icon(Icons.business_outlined, size: AppIconSizes.xs, color: sem.subtleText),
                        const SizedBox(width: 5),
                        Expanded(
                          child: Text(
                            item.supplierName.isNotEmpty ? item.supplierName : 'Origin: ${item.countryOfOrigin}',
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: textTheme.bodySmall?.copyWith(color: sem.mutedText),
                          ),
                        ),
                      ],
                    ),
                  ),
                  const SizedBox(width: AppSpacing.sm),
                  Text(
                    '${item.currency} ${item.unitPrice.toStringAsFixed(2)} / ${item.unit}',
                    style: textTheme.bodyMedium?.copyWith(
                      fontWeight: FontWeight.w700,
                      color: sem.accentText,
                    ),
                  ),
                ],
              ),
            ],
          ),
        ),
      ),
    );
  }

  Widget _buildDutyPill(String title, String value, Color color, {bool isBold = false}) {
    return Column(
      children: [
        Text(
          title,
          style: TextStyle(
            fontSize: 10.5,
            fontWeight: FontWeight.w600,
            color: color,
          ),
        ),
        const SizedBox(height: 2),
        Text(
          value,
          style: TextStyle(
            fontSize: 12.5,
            fontWeight: isBold ? FontWeight.w800 : FontWeight.w600,
            color: isBold ? color : null,
          ),
        ),
      ],
    );
  }
}
