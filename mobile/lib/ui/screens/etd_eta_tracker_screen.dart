import 'dart:async';
import 'package:flutter/material.dart';
import '../../constants/app_colors.dart';
import '../../constants/app_design_system.dart';
import '../../database/db_helper.dart';
import '../../models/shipment.dart';
import '../../services/company_service.dart';
import '../widgets/app_state_view.dart';
import '../widgets/shipment_detail_sheet.dart';
import '../widgets/company_switcher_badge.dart';

class EtdEtaTrackerScreen extends StatefulWidget {
  const EtdEtaTrackerScreen({super.key});

  @override
  State<EtdEtaTrackerScreen> createState() => _EtdEtaTrackerScreenState();
}

class _EtdEtaTrackerScreenState extends State<EtdEtaTrackerScreen> {
  static const int _pageSize = 50;

  List<Shipment> _shipments = [];
  bool _loading = true;
  bool _loadingMore = false;
  bool _hasMore = true;
  bool _dirty = false;
  int _requestGeneration = 0;
  String? _errorMessage;
  String _rangeFilter = 'all'; // all, week, 15days, delayed
  String _search = '';
  int _lastDataVersion = -1;
  String _lastCompanyId = '';
  late final TextEditingController _searchController;
  late final ScrollController _scrollController;
  Timer? _debounceTimer;

  @override
  void initState() {
    super.initState();
    _searchController = TextEditingController();
    _scrollController = ScrollController()..addListener(_onScroll);
    CompanyService.instance.addListener(_onDataSourceChanged);
    DBHelper.instance.dataVersion.addListener(_onDataSourceChanged);
    _loadData();
  }

  @override
  void dispose() {
    CompanyService.instance.removeListener(_onDataSourceChanged);
    DBHelper.instance.dataVersion.removeListener(_onDataSourceChanged);
    _debounceTimer?.cancel();
    _scrollController.dispose();
    _searchController.dispose();
    super.dispose();
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (_dirty && TickerMode.valuesOf(context).enabled) {
      _dirty = false;
      _loadData();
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
      _loadData();
    }
  }

  void _onScroll() {
    if (_loading || _loadingMore || !_hasMore || !_scrollController.hasClients) return;
    final pos = _scrollController.position;
    if (pos.pixels >= pos.maxScrollExtent - 300) {
      _loadMore();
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
      _loadData();
    });
  }

  Future<void> _loadData() async {
    final gen = ++_requestGeneration;
    _lastDataVersion = DBHelper.instance.dataVersion.value;
    _lastCompanyId = CompanyService.instance.activeCompany.id;
    _dirty = false;
    setState(() {
      _loading = true;
      _loadingMore = false;
      _errorMessage = null;
    });
    try {
      final list = await DBHelper.instance.getShipmentsWithEtdEta(
        rangeFilter: _rangeFilter,
        search: _search,
        limit: _pageSize,
        offset: 0,
      );
      if (mounted && gen == _requestGeneration) {
        setState(() {
          _shipments = list;
          _hasMore = list.length >= _pageSize;
        });
      }
    } catch (e, st) {
      debugPrint('Error loading ETD/ETA: $e\n$st');
      if (mounted && gen == _requestGeneration) {
        setState(() {
          _errorMessage = 'Could not load ETD/ETA timeline records.';
        });
      }
    } finally {
      if (mounted && gen == _requestGeneration) setState(() => _loading = false);
    }
  }

  Future<void> _loadMore() async {
    final gen = _requestGeneration;
    setState(() => _loadingMore = true);
    try {
      final nextPage = await DBHelper.instance.getShipmentsWithEtdEta(
        rangeFilter: _rangeFilter,
        search: _search,
        limit: _pageSize,
        offset: _shipments.length,
      );
      if (mounted && gen == _requestGeneration) {
        setState(() {
          _shipments.addAll(nextPage);
          _hasMore = nextPage.length >= _pageSize;
        });
      }
    } catch (e) {
      debugPrint('Error loading more ETD/ETA: $e');
    } finally {
      if (mounted && gen == _requestGeneration) setState(() => _loadingMore = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final sem = AppSemanticColors.of(context);

    return Scaffold(
      appBar: AppBar(
        title: const Text('Shipments ETD - ETA'),
        actions: const [
          CompanySwitcherBadge(),
          SizedBox(width: 14),
        ],
      ),
      body: RefreshIndicator(
        onRefresh: _loadData,
        child: Column(
          children: [
            // Search Input
            Padding(
              padding: const EdgeInsets.fromLTRB(AppSpacing.lg, AppSpacing.md, AppSpacing.lg, 6),
              child: TextField(
                controller: _searchController,
                onChanged: _onSearchChanged,
                decoration: InputDecoration(
                  hintText: 'Search by Invoice, Vessel, Supplier...',
                  prefixIcon: Icon(Icons.search, size: AppIconSizes.md, color: sem.mutedText),
                  suffixIcon: _search.isNotEmpty
                      ? IconButton(
                          tooltip: 'Clear search',
                          icon: const Icon(Icons.clear, size: AppIconSizes.md),
                          onPressed: () {
                            _debounceTimer?.cancel();
                            _searchController.clear();
                            setState(() => _search = '');
                            _loadData();
                          },
                        )
                      : null,
                ),
              ),
            ),

            // Time Range Filter Segment
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: AppSpacing.lg, vertical: 6),
              child: Row(
                children: [
                  _buildSegmentButton('All ETD/ETA', 'all'),
                  const SizedBox(width: 6),
                  _buildSegmentButton('Next 7 Days', 'week'),
                  const SizedBox(width: 6),
                  _buildSegmentButton('Next 15 Days', '15days'),
                  const SizedBox(width: 6),
                  _buildSegmentButton('Delayed', 'delayed', isAlert: true),
                ],
              ),
            ),
            const SizedBox(height: 6),

            // List of ETD-ETA Timelines
            Expanded(
              child: _loading
                  ? const AppLoadingView(message: 'Loading ETD/ETA schedules...')
                  : _errorMessage != null
                      ? AppErrorView(
                          title: 'Timeline Unavailable',
                          message: _errorMessage!,
                          onRetry: _loadData,
                        )
                      : _shipments.isEmpty
                          ? const AppEmptyView(
                              icon: Icons.schedule,
                              title: 'No matching ETD/ETA shipments found',
                              subtitle: 'Try selecting All ETD/ETA or clearing the search filter.',
                            )
                          : ListView.builder(
                              controller: _scrollController,
                              scrollCacheExtent: const ScrollCacheExtent.pixels(600),
                              padding: const EdgeInsets.only(bottom: AppSpacing.xl),
                              itemCount: _shipments.length + (_loadingMore ? 1 : 0),
                              itemBuilder: (context, index) {
                                if (index >= _shipments.length) {
                                  return const Padding(
                                    padding: EdgeInsets.all(16),
                                    child: Center(child: CircularProgressIndicator(strokeWidth: 2)),
                                  );
                                }
                                final item = _shipments[index];
                                return RepaintBoundary(
                                  child: _buildTimelineCard(item),
                                );
                              },
                            ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _buildSegmentButton(String label, String value, {bool isAlert = false}) {
    final sem = AppSemanticColors.of(context);
    final isSelected = _rangeFilter == value;
    final activeColor = isAlert ? sem.danger : AppColors.primary;

    return Expanded(
      child: InkWell(
        onTap: () {
          setState(() => _rangeFilter = value);
          _loadData();
        },
        borderRadius: BorderRadius.circular(AppSpacing.sm),
        child: Container(
          constraints: const BoxConstraints(minHeight: 40),
          padding: const EdgeInsets.symmetric(vertical: 9, horizontal: 4),
          alignment: Alignment.center,
          decoration: BoxDecoration(
            color: isSelected ? activeColor : sem.cardBackground,
            borderRadius: BorderRadius.circular(AppSpacing.sm),
            border: Border.all(
              color: isSelected ? activeColor : sem.border,
            ),
          ),
          child: Text(
            label,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(
              fontSize: 11,
              fontWeight: isSelected ? FontWeight.bold : FontWeight.w500,
              color: isSelected ? Colors.white : sem.mutedText,
            ),
          ),
        ),
      ),
    );
  }

  Widget _buildTimelineCard(Shipment s) {
    final sem = AppSemanticColors.of(context);
    final textTheme = Theme.of(context).textTheme;
    final days = s.daysUntilEta;
    final isAir = s.shipmentMode.toUpperCase().contains('AIR');

    double transitProgress = 0.5;
    final etdDt = s.etdDate;
    final etaDt = s.etaDate;
    if (etdDt != null && etaDt != null && etaDt.isAfter(etdDt)) {
      final totalDuration = etaDt.difference(etdDt).inHours;
      final elapsed = DateTime.now().difference(etdDt).inHours;
      if (totalDuration > 0) {
        transitProgress = (elapsed / totalDuration).clamp(0.05, 0.95);
      }
    }

    return Card(
      child: InkWell(
        onTap: () => ShipmentDetailSheet.show(context, s),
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
                      s.invoiceNumber,
                      style: textTheme.titleMedium?.copyWith(fontWeight: FontWeight.w700),
                    ),
                  ),
                  if (days != null) ...[
                    Container(
                      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
                      decoration: BoxDecoration(
                        color: s.isDelayed
                            ? sem.dangerBg
                            : (days == 0 ? sem.warningBg : sem.successBg),
                        borderRadius: BorderRadius.circular(AppSpacing.badgeRadius),
                        border: Border.all(
                          color: s.isDelayed
                              ? sem.danger
                              : (days == 0 ? sem.warning : sem.success),
                        ),
                      ),
                      child: Text(
                        s.isDelayed
                            ? 'Delayed ${days.abs()}d'
                            : (days == 0 ? 'Arriving Today' : '$days Days Left'),
                        style: TextStyle(
                          fontSize: 11,
                          fontWeight: FontWeight.bold,
                          color: s.isDelayed
                              ? sem.danger
                              : (days == 0 ? sem.warning : sem.success),
                        ),
                      ),
                    ),
                  ],
                ],
              ),
              const SizedBox(height: 3),
              Text(
                s.supplierName,
                style: textTheme.bodySmall?.copyWith(color: sem.mutedText),
              ),
              const SizedBox(height: AppSpacing.lg),

              Stack(
                alignment: Alignment.centerLeft,
                children: [
                  Container(
                    height: 6,
                    decoration: BoxDecoration(
                      color: sem.border,
                      borderRadius: BorderRadius.circular(3),
                    ),
                  ),
                  FractionallySizedBox(
                    widthFactor: transitProgress,
                    child: Container(
                      height: 6,
                      decoration: BoxDecoration(
                        color: s.isDelayed ? sem.danger : AppColors.accent,
                        borderRadius: BorderRadius.circular(3),
                      ),
                    ),
                  ),
                ],
              ),
              const SizedBox(height: AppSpacing.md),

              Row(
                mainAxisAlignment: MainAxisAlignment.spaceBetween,
                children: [
                  Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Row(
                        children: [
                          const Icon(Icons.trip_origin, size: 12, color: AppColors.accent),
                          const SizedBox(width: AppSpacing.xs),
                          Text('ETD (Departure)', style: textTheme.labelSmall?.copyWith(color: sem.mutedText)),
                        ],
                      ),
                      const SizedBox(height: 3),
                      Text(
                        s.etd.isNotEmpty ? s.etd : 'Pending',
                        style: textTheme.bodyMedium?.copyWith(fontWeight: FontWeight.bold),
                      ),
                    ],
                  ),
                  Icon(
                    isAir ? Icons.airplanemode_active : Icons.directions_boat,
                    size: AppIconSizes.md,
                    color: s.isDelayed ? sem.danger : AppColors.accent,
                  ),
                  Column(
                    crossAxisAlignment: CrossAxisAlignment.end,
                    children: [
                      Row(
                        children: [
                          Text('ETA (Arrival)', style: textTheme.labelSmall?.copyWith(color: sem.mutedText)),
                          const SizedBox(width: AppSpacing.xs),
                          Icon(Icons.location_on, size: 12, color: sem.success),
                        ],
                      ),
                      const SizedBox(height: 3),
                      Text(
                        s.eta.isNotEmpty ? s.eta : 'Pending',
                        style: textTheme.bodyMedium?.copyWith(fontWeight: FontWeight.bold),
                      ),
                    ],
                  ),
                ],
              ),

              const SizedBox(height: 10),
              Divider(height: 1, color: sem.divider),
              const SizedBox(height: 10),

              Row(
                mainAxisAlignment: MainAxisAlignment.spaceBetween,
                children: [
                  Expanded(
                    child: Text(
                      s.vesselName.isNotEmpty ? s.vesselName : 'Direct Shipment',
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: textTheme.bodySmall?.copyWith(color: sem.mutedText),
                    ),
                  ),
                  if (s.containerNumber.isNotEmpty)
                    Text(
                      'Container: ${s.containerNumber}',
                      style: textTheme.labelMedium?.copyWith(
                        fontWeight: FontWeight.w600,
                        fontFamily: 'monospace',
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
