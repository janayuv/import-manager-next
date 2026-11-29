import 'package:flutter/material.dart';
import 'package:intl/intl.dart';
import '../../constants/app_colors.dart';
import '../../constants/app_design_system.dart';
import '../../models/shipment.dart';
import 'status_badge.dart';

class ShipmentCard extends StatelessWidget {
  final Shipment shipment;
  final VoidCallback? onTap;

  const ShipmentCard({
    super.key,
    required this.shipment,
    this.onTap,
  });

  @override
  Widget build(BuildContext context) {
    final sem = AppSemanticColors.of(context);
    final textTheme = Theme.of(context).textTheme;

    final currencyFormatter = NumberFormat.currency(
      symbol: shipment.invoiceCurrency == 'USD'
          ? '\$'
          : (shipment.invoiceCurrency == 'EUR' ? '€' : '₹ '),
      decimalDigits: 2,
    );

    final days = shipment.daysUntilEta;
    Widget etaBadge;

    if (days != null) {
      if (days < 0 && !shipment.status.toLowerCase().contains('deliver')) {
        etaBadge = Container(
          padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
          decoration: BoxDecoration(
            color: sem.dangerBg,
            borderRadius: BorderRadius.circular(AppSpacing.badgeRadius),
            border: Border.all(color: sem.danger, width: 0.8),
          ),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              Icon(Icons.warning_amber_rounded, size: AppIconSizes.xs, color: sem.danger),
              const SizedBox(width: AppSpacing.xs),
              Text(
                'Delayed ${days.abs()}d',
                style: TextStyle(
                  color: sem.danger,
                  fontSize: 11,
                  fontWeight: FontWeight.bold,
                ),
              ),
            ],
          ),
        );
      } else if (days == 0) {
        etaBadge = Container(
          padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
          decoration: BoxDecoration(
            color: sem.warningBg,
            borderRadius: BorderRadius.circular(AppSpacing.badgeRadius),
            border: Border.all(color: sem.warning, width: 0.8),
          ),
          child: Text(
            'Arriving Today',
            style: TextStyle(
              color: sem.warning,
              fontSize: 11,
              fontWeight: FontWeight.bold,
            ),
          ),
        );
      } else {
        etaBadge = Container(
          padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
          decoration: BoxDecoration(
            color: sem.successBg,
            borderRadius: BorderRadius.circular(AppSpacing.badgeRadius),
            border: Border.all(color: sem.success.withAlpha(110), width: 0.8),
          ),
          child: Text(
            'In $days days',
            style: TextStyle(
              color: sem.success,
              fontSize: 11,
              fontWeight: FontWeight.bold,
            ),
          ),
        );
      }
    } else {
      etaBadge = const SizedBox.shrink();
    }

    return Card(
      child: InkWell(
        onTap: onTap,
        borderRadius: BorderRadius.circular(AppSpacing.cardRadius),
        child: Padding(
          padding: AppSpacing.cardPadding,
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              // Header: Invoice No + Status
              Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          shipment.invoiceNumber,
                          style: textTheme.titleMedium?.copyWith(fontWeight: FontWeight.w700),
                        ),
                        const SizedBox(height: AppSpacing.xxs),
                        Text(
                          shipment.supplierName.isNotEmpty
                              ? shipment.supplierName
                              : 'Supplier #${shipment.supplierId}',
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: textTheme.bodySmall?.copyWith(
                            color: sem.mutedText,
                            fontWeight: FontWeight.w500,
                          ),
                        ),
                      ],
                    ),
                  ),
                  const SizedBox(width: AppSpacing.sm),
                  StatusBadge(status: shipment.status),
                ],
              ),
              const SizedBox(height: AppSpacing.md),

              // Mode, Vessel / Container
              Container(
                padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
                decoration: BoxDecoration(
                  color: sem.elevatedSurface,
                  borderRadius: BorderRadius.circular(AppSpacing.sm),
                ),
                child: Row(
                  children: [
                    Icon(
                      shipment.shipmentMode.toUpperCase().contains('AIR')
                          ? Icons.airplanemode_active
                          : Icons.directions_boat,
                      size: AppIconSizes.sm,
                      color: AppColors.accent,
                    ),
                    const SizedBox(width: AppSpacing.sm),
                    Expanded(
                      child: Text(
                        shipment.vesselName.isNotEmpty
                            ? shipment.vesselName
                            : (shipment.blAwbNumber.isNotEmpty ? 'BL: ${shipment.blAwbNumber}' : 'Direct Shipment'),
                        style: textTheme.bodySmall?.copyWith(
                          color: Theme.of(context).colorScheme.onSurface,
                          fontWeight: FontWeight.w600,
                        ),
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                      ),
                    ),
                    if (shipment.containerNumber.isNotEmpty) ...[
                      const SizedBox(width: 6),
                      Text(
                        '#${shipment.containerNumber}',
                        style: textTheme.labelSmall?.copyWith(
                          color: sem.mutedText,
                          fontFamily: 'monospace',
                        ),
                      ),
                    ],
                  ],
                ),
              ),

              const SizedBox(height: AppSpacing.md),

              // ETD -> ETA timeline row
              Row(
                mainAxisAlignment: MainAxisAlignment.spaceBetween,
                children: [
                  Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text('ETD (Depart)', style: textTheme.labelSmall?.copyWith(color: sem.mutedText)),
                      const SizedBox(height: AppSpacing.xxs),
                      Text(
                        shipment.etd.isNotEmpty ? shipment.etd : 'TBD',
                        style: textTheme.bodyMedium?.copyWith(fontWeight: FontWeight.w600),
                      ),
                    ],
                  ),
                  Icon(Icons.arrow_forward_rounded, size: AppIconSizes.sm, color: sem.subtleText),
                  Column(
                    crossAxisAlignment: CrossAxisAlignment.end,
                    children: [
                      Text('ETA (Arrival)', style: textTheme.labelSmall?.copyWith(color: sem.mutedText)),
                      const SizedBox(height: AppSpacing.xxs),
                      Text(
                        shipment.eta.isNotEmpty ? shipment.eta : 'TBD',
                        style: textTheme.bodyMedium?.copyWith(fontWeight: FontWeight.w600),
                      ),
                    ],
                  ),
                ],
              ),

              const SizedBox(height: 10),
              Divider(height: 1, thickness: 0.8, color: sem.divider),
              const SizedBox(height: 10),

              // Bottom value and ETA badge
              Row(
                mainAxisAlignment: MainAxisAlignment.spaceBetween,
                children: [
                  Text(
                    currencyFormatter.format(shipment.invoiceValue),
                    style: textTheme.titleSmall?.copyWith(
                      fontWeight: FontWeight.w700,
                      color: sem.accentText,
                    ),
                  ),
                  etaBadge,
                ],
              ),
            ],
          ),
        ),
      ),
    );
  }
}
