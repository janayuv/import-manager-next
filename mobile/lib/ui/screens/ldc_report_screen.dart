import 'dart:async';
import 'package:flutter/material.dart';
import 'package:intl/intl.dart';
import '../../constants/app_colors.dart';
import '../../constants/app_design_system.dart';
import '../../database/db_helper.dart';
import '../../models/landed_cost.dart';
import '../../services/company_service.dart';
import '../widgets/app_state_view.dart';
import '../widgets/ldc_row_card.dart';
import '../widgets/company_switcher_badge.dart';

class LdcReportScreen extends StatefulWidget {
  const LdcReportScreen({super.key});

  @override
  State<LdcReportScreen> createState() => _LdcReportScreenState();
}

class _LdcReportScreenState extends State<LdcReportScreen> {
  List<LandedCostRow> _rows = [];
  LandedCostSummary? _summary;
  bool _loading = true;
  bool _dirty = false;
  int _requestGeneration = 0;
  String? _errorMessage;
  String _search = '';
  int _lastDataVersion = -1;
  String _lastCompanyId = '';
  late final TextEditingController _searchController;
  Timer? _debounceTimer;

  @override
  void initState() {
    super.initState();
    _searchController = TextEditingController();
    CompanyService.instance.addListener(_onDataSourceChanged);
    DBHelper.instance.dataVersion.addListener(_onDataSourceChanged);
    _loadReport();
  }

  @override
  void dispose() {
    CompanyService.instance.removeListener(_onDataSourceChanged);
    DBHelper.instance.dataVersion.removeListener(_onDataSourceChanged);
    _debounceTimer?.cancel();
    _searchController.dispose();
    super.dispose();
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (_dirty && TickerMode.valuesOf(context).enabled) {
      _dirty = false;
      _loadReport();
    }
  }

  void _onDataSourceChanged() {
    if (!mounted) return;
    final currentVer = DBHelper.instance.dataVersion.value;
    final currentComp = CompanyService.instance.activeCompany.id;
    if (currentVer != _lastDataVersion || currentComp != _lastCompanyId) {
      if (!TickerMode.valuesOf(context).enabled) {
        _dirty = true;
        return;
      }
      _dirty = false;
      _loadReport();
    }
  }

  void _onSearchChanged(String val) {
    if ((_search.isEmpty && val.isNotEmpty) || (_search.isNotEmpty && val.isEmpty)) {
      setState(() => _search = val);
    } else {
      _search = val;
    }
    _debounceTimer?.cancel();
    _debounceTimer = Timer(const Duration(milliseconds: 250), () {
      if (!mounted) return;
      _loadReport();
    });
  }

  Future<void> _loadReport() async {
    final gen = ++_requestGeneration;
    _lastDataVersion = DBHelper.instance.dataVersion.value;
    _lastCompanyId = CompanyService.instance.activeCompany.id;
    _dirty = false;
    setState(() {
      _loading = true;
      _errorMessage = null;
    });
    try {
      final data = await DBHelper.instance.getLandedCostRows(search: _search);
      final sum = LandedCostSummary.fromRows(data);
      if (mounted && gen == _requestGeneration) {
        setState(() {
          _rows = data;
          _summary = sum;
        });
      }
    } catch (e, st) {
      debugPrint('Error loading LDC report: $e\n$st');
      if (mounted && gen == _requestGeneration) {
        setState(() {
          _errorMessage = 'Could not load Landed Duty Cost records.';
        });
      }
    } finally {
      if (mounted && gen == _requestGeneration) setState(() => _loading = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final sem = AppSemanticColors.of(context);
    final isDark = Theme.of(context).brightness == Brightness.dark;
    final textTheme = Theme.of(context).textTheme;
    final currencyFormatter = NumberFormat.currency(symbol: '₹ ', decimalDigits: 0);

    return Scaffold(
      appBar: AppBar(
        title: const Text('Landed Duty Cost (LDC)'),
        actions: const [
          CompanySwitcherBadge(),
          SizedBox(width: 14),
        ],
      ),
      body: RefreshIndicator(
        onRefresh: _loadReport,
        child: Column(
          children: [
            // KPI Summary Dashboard Card
            if (_summary != null) ...[
              Container(
                margin: const EdgeInsets.fromLTRB(AppSpacing.lg, AppSpacing.md, AppSpacing.lg, 6),
                padding: const EdgeInsets.all(14),
                decoration: BoxDecoration(
                  gradient: LinearGradient(
                    colors: isDark
                        ? [AppColors.primaryDark.withAlpha(80), AppColors.darkSurface]
                        : [AppColors.primary.withAlpha(18), AppColors.lightSurface],
                    begin: Alignment.topLeft,
                    end: Alignment.bottomRight,
                  ),
                  borderRadius: BorderRadius.circular(AppSpacing.cardRadius),
                  border: Border.all(color: AppColors.primary.withAlpha(80)),
                ),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    AnimatedBuilder(
                      animation: CompanyService.instance,
                      builder: (context, _) {
                        final active = CompanyService.instance.activeCompany;
                        return Row(
                          children: [
                            Container(
                              padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                              decoration: BoxDecoration(
                                color: AppColors.primary,
                                borderRadius: BorderRadius.circular(4),
                              ),
                              child: Text(
                                active.shortCode,
                                style: const TextStyle(
                                  fontSize: 10,
                                  fontWeight: FontWeight.bold,
                                  color: Colors.white,
                                ),
                              ),
                            ),
                            const SizedBox(width: AppSpacing.sm),
                            Expanded(
                              child: Text(
                                active.name,
                                style: textTheme.labelLarge,
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                              ),
                            ),
                            if (active.iecCode != null && active.iecCode!.isNotEmpty)
                              Text(
                                'IEC: ${active.iecCode}',
                                style: textTheme.labelSmall?.copyWith(color: sem.mutedText),
                              ),
                          ],
                        );
                      },
                    ),
                    const SizedBox(height: 10),
                    Divider(height: 1, color: sem.divider),
                    const SizedBox(height: 10),
                    Row(
                      mainAxisAlignment: MainAxisAlignment.spaceBetween,
                      children: [
                        Text(
                          'TOTAL LANDED COST (EXCL. IGST)',
                          style: textTheme.labelSmall?.copyWith(
                            color: sem.mutedText,
                            fontWeight: FontWeight.bold,
                            letterSpacing: 0.5,
                          ),
                        ),
                        const Icon(Icons.analytics_outlined, size: AppIconSizes.sm, color: AppColors.accent),
                      ],
                    ),
                    const SizedBox(height: 6),
                    Text(
                      currencyFormatter.format(_summary!.totalLandedCostExIgst),
                      style: textTheme.headlineSmall?.copyWith(
                        fontSize: 22,
                        fontWeight: FontWeight.w800,
                        letterSpacing: -0.5,
                      ),
                    ),
                    const SizedBox(height: AppSpacing.md),
                    Divider(height: 1, color: sem.divider),
                    const SizedBox(height: 10),
                    Row(
                      mainAxisAlignment: MainAxisAlignment.spaceBetween,
                      children: [
                        _buildSubMetric(context, 'Assessable Base', currencyFormatter.format(_summary!.totalAssessableValue)),
                        _buildSubMetric(context, 'Customs Duty', currencyFormatter.format(_summary!.totalBasicDuties), color: AppColors.bcdColor),
                        _buildSubMetric(context, 'Expenses', currencyFormatter.format(_summary!.totalBasicExpenses)),
                        _buildSubMetric(context, 'IGST', currencyFormatter.format(_summary!.totalIgst), color: AppColors.igstColor),
                      ],
                    ),
                  ],
                ),
              ),
            ],

            // Search Bar
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: AppSpacing.lg, vertical: 6),
              child: TextField(
                controller: _searchController,
                onChanged: _onSearchChanged,
                decoration: InputDecoration(
                  hintText: 'Filter by Part No, Invoice No, Description...',
                  prefixIcon: Icon(Icons.search, size: AppIconSizes.md, color: sem.mutedText),
                  suffixIcon: _search.isNotEmpty
                      ? IconButton(
                          tooltip: 'Clear search',
                          icon: const Icon(Icons.clear, size: AppIconSizes.md),
                          onPressed: () {
                            _debounceTimer?.cancel();
                            _searchController.clear();
                            setState(() => _search = '');
                            _loadReport();
                          },
                        )
                      : null,
                ),
              ),
            ),
            const SizedBox(height: AppSpacing.xs),

            // LDC Item Cards
            Expanded(
              child: _loading
                  ? const AppLoadingView(message: 'Calculating landed duty cost...')
                  : _errorMessage != null
                      ? AppErrorView(
                          title: 'LDC Report Error',
                          message: _errorMessage!,
                          onRetry: _loadReport,
                        )
                      : _rows.isEmpty
                          ? const AppEmptyView(
                              icon: Icons.assessment_outlined,
                              title: 'No Landed Duty Cost records found',
                              subtitle: 'Clear your filter or restore an updated .imbk2 backup.',
                            )
                          : ListView.builder(
                              scrollCacheExtent: const ScrollCacheExtent.pixels(600),
                              padding: const EdgeInsets.only(bottom: AppSpacing.xl),
                              itemCount: _rows.length,
                              itemBuilder: (context, index) {
                                return RepaintBoundary(
                                  child: LdcRowCard(row: _rows[index]),
                                );
                              },
                            ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _buildSubMetric(BuildContext context, String label, String value, {Color? color}) {
    final sem = AppSemanticColors.of(context);
    final textTheme = Theme.of(context).textTheme;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(label, style: textTheme.labelSmall?.copyWith(fontSize: 10, color: sem.mutedText)),
        const SizedBox(height: AppSpacing.xxs),
        Text(
          value,
          style: textTheme.labelMedium?.copyWith(
            fontWeight: FontWeight.bold,
            color: color ?? Theme.of(context).colorScheme.onSurface,
          ),
        ),
      ],
    );
  }
}
