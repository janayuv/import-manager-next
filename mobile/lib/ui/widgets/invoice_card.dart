import 'package:flutter/material.dart';
import 'package:intl/intl.dart';
import '../../constants/app_colors.dart';
import '../../constants/app_design_system.dart';
import '../../models/invoice.dart';
import 'status_badge.dart';

class InvoiceCard extends StatelessWidget {
  final Invoice invoice;
  final VoidCallback? onTap;

  const InvoiceCard({
    super.key,
    required this.invoice,
    this.onTap,
  });

  @override
  Widget build(BuildContext context) {
    final sem = AppSemanticColors.of(context);
    final textTheme = Theme.of(context).textTheme;

    final currencyFormatter = NumberFormat.currency(
      symbol: invoice.currency == 'USD'
          ? '\$'
          : (invoice.currency == 'EUR' ? '€' : '₹ '),
      decimalDigits: 2,
    );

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
                      invoice.invoiceNumber,
                      style: textTheme.titleMedium?.copyWith(fontWeight: FontWeight.w700),
                    ),
                  ),
                  StatusBadge(status: invoice.status),
                ],
              ),
              const SizedBox(height: AppSpacing.xs),
              Text(
                invoice.supplierName.isNotEmpty ? invoice.supplierName : 'Supplier #${invoice.supplierId}',
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: textTheme.bodySmall?.copyWith(
                  color: sem.mutedText,
                  fontWeight: FontWeight.w500,
                ),
              ),
              const SizedBox(height: AppSpacing.md),
              Divider(height: 1, color: sem.divider),
              const SizedBox(height: AppSpacing.md),
              Row(
                mainAxisAlignment: MainAxisAlignment.spaceBetween,
                children: [
                  Row(
                    children: [
                      Icon(Icons.calendar_today_outlined, size: AppIconSizes.xs, color: sem.subtleText),
                      const SizedBox(width: 5),
                      Text(
                        invoice.invoiceDate.isNotEmpty ? invoice.invoiceDate : 'No Date',
                        style: textTheme.bodySmall?.copyWith(color: sem.mutedText),
                      ),
                      const SizedBox(width: AppSpacing.md),
                      Container(
                        padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                        decoration: BoxDecoration(
                          color: sem.infoBg,
                          borderRadius: BorderRadius.circular(4),
                        ),
                        child: Text(
                          '${invoice.lineCount} Lines',
                          style: TextStyle(
                            fontSize: 11,
                            fontWeight: FontWeight.w600,
                            color: AppColors.accent,
                          ),
                        ),
                      ),
                    ],
                  ),
                  Text(
                    currencyFormatter.format(invoice.invoiceValue),
                    style: textTheme.titleSmall?.copyWith(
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
}
