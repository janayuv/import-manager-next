import 'dart:async';
import 'package:flutter/material.dart';
import '../../constants/app_colors.dart';
import '../../constants/app_design_system.dart';
import '../../database/db_helper.dart';
import '../../models/shipment.dart';
import '../../services/company_service.dart';
import '../widgets/app_state_view.dart';
import '../widgets/shipment_card.dart';
import '../widgets/shipment_detail_sheet.dart';
import '../widgets/company_switcher_badge.dart';

class UpcomingShipmentsScreen extends StatefulWidget {
  const UpcomingShipmentsScreen({super.key});

  @override
  State<UpcomingShipmentsScreen> createState() => _UpcomingShipmentsScreenState();
}

class _UpcomingShipmentsScreenState extends State<UpcomingShipmentsScreen> {
  List<Shipment> _shipments = [];
  bool _loading = true;
  String? _errorMessage;
  String _searchQuery = '';
  String _selectedStatus = 'all';
  late final TextEditingController _searchController;
  Timer? _debounceTimer;

  final List<Map<String, String>> _statusFilters = [
    {'label': 'All Active', 'value': 'all'},
    {'label': 'In-Transit', 'value': 'in-transit'},
    {'label': 'Customs', 'value': 'customs-clearance'},
    {'label': 'Ready Dly', 'value': 'ready-dly'},
    {'label': 'Docs Rcvd', 'value': 'docs-rcvd'},
  ];

  @override
  void initState() {
    super.initState();
    _searchController = TextEditingController();
    CompanyService.instance.addListener(_onCompanyChanged);
    _loadShipments();
  }

  @override
  void dispose() {
    CompanyService.instance.removeListener(_onCompanyChanged);
    _debounceTimer?.cancel();
    _searchController.dispose();
    super.dispose();
  }

  void _onCompanyChanged() {
    if (mounted) {
      _loadShipments();
    }
  }

  void _onSearchChanged(String val) {
    if ((_searchQuery.isEmpty && val.isNotEmpty) || (_searchQuery.isNotEmpty && val.isEmpty)) {
      setState(() => _searchQuery = val);
    } else {
      _searchQuery = val;
    }
    _debounceTimer?.cancel();
    _debounceTimer = Timer(const Duration(milliseconds: 250), () {
      if (!mounted) return;
      _loadShipments();
    });
  }

  Future<void> _loadShipments() async {
    setState(() {
      _loading = true;
      _errorMessage = null;
    });
    try {
      final list = await DBHelper.instance.getUpcomingShipments(
        search: _searchQuery,
        statusFilter: _selectedStatus,
      );
      if (mounted) {
        setState(() {
          _shipments = list;
        });
      }
    } catch (e, st) {
      debugPrint('Error loading upcoming shipments: $e\n$st');
      if (mounted) {
        setState(() {
          _errorMessage = 'Could not load upcoming shipments. Pull down or tap Retry.';
        });
      }
    } finally {
      if (mounted) setState(() => _loading = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final sem = AppSemanticColors.of(context);
    final inTransitCount = _shipments.where((s) => s.status.toLowerCase() == 'in-transit').length;
    final customsCount = _shipments.where((s) => s.status.toLowerCase() == 'customs-clearance').length;

    return Scaffold(
      appBar: AppBar(
        title: const Text('Upcoming Shipments'),
        actions: const [
          CompanySwitcherBadge(),
          SizedBox(width: 14),
        ],
      ),
      body: RefreshIndicator(
        onRefresh: _loadShipments,
        child: Column(
          children: [
            // KPI Summary Counters
            Padding(
              padding: const EdgeInsets.fromLTRB(AppSpacing.lg, AppSpacing.md, AppSpacing.lg, 6),
              child: Row(
                children: [
                  _buildCounterCard('Total Active', '${_shipments.length}', AppColors.accent),
                  const SizedBox(width: AppSpacing.sm),
                  _buildCounterCard('In Transit', '$inTransitCount', sem.info),
                  const SizedBox(width: AppSpacing.sm),
                  _buildCounterCard('Customs', '$customsCount', AppColors.customsClearanceLight),
                ],
              ),
            ),

            // Search Bar
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: AppSpacing.lg, vertical: AppSpacing.sm),
              child: TextField(
                controller: _searchController,
                onChanged: _onSearchChanged,
                decoration: InputDecoration(
                  hintText: 'Search by Invoice, Supplier, Vessel...',
                  prefixIcon: Icon(Icons.search, size: AppIconSizes.md, color: sem.mutedText),
                  suffixIcon: _searchQuery.isNotEmpty
                      ? IconButton(
                          tooltip: 'Clear search',
                          icon: const Icon(Icons.clear, size: AppIconSizes.md),
                          onPressed: () {
                            _debounceTimer?.cancel();
                            _searchController.clear();
                            setState(() => _searchQuery = '');
                            _loadShipments();
                          },
                        )
                      : null,
                ),
              ),
            ),

            // Filter Chips
            SizedBox(
              height: 40,
              child: ListView.builder(
                scrollDirection: Axis.horizontal,
                padding: const EdgeInsets.symmetric(horizontal: AppSpacing.lg),
                itemCount: _statusFilters.length,
                itemBuilder: (context, index) {
                  final filter = _statusFilters[index];
                  final isSelected = _selectedStatus == filter['value'];
                  return Padding(
                    padding: const EdgeInsets.only(right: AppSpacing.sm),
                    child: ChoiceChip(
                      label: Text(
                        filter['label']!,
                        style: TextStyle(
                          fontSize: 12,
                          fontWeight: isSelected ? FontWeight.bold : FontWeight.w500,
                          color: isSelected ? Colors.white : sem.mutedText,
                        ),
                      ),
                      selected: isSelected,
                      selectedColor: AppColors.primary,
                      backgroundColor: sem.cardBackground,
                      shape: RoundedRectangleBorder(
                        borderRadius: BorderRadius.circular(AppSpacing.sm),
                        side: BorderSide(
                          color: isSelected ? AppColors.primary : sem.border,
                        ),
                      ),
                      onSelected: (selected) {
                        if (selected) {
                          setState(() => _selectedStatus = filter['value']!);
                          _loadShipments();
                        }
                      },
                    ),
                  );
                },
              ),
            ),
            const SizedBox(height: AppSpacing.sm),

            // Shipments List / Grid
            Expanded(
              child: _loading
                  ? const AppLoadingView(message: 'Loading upcoming shipments...')
                  : _errorMessage != null
                      ? AppErrorView(
                          title: 'Shipments Unavailable',
                          message: _errorMessage!,
                          onRetry: _loadShipments,
                        )
                      : _shipments.isEmpty
                          ? const AppEmptyView(
                              icon: Icons.inventory_2_outlined,
                              title: 'No upcoming shipments found',
                              subtitle: 'Try clearing your search or selecting All Active.',
                            )
                          : LayoutBuilder(
                              builder: (context, constraints) {
                                if (constraints.maxWidth >= AppBreakpoints.tablet) {
                                  final cols = constraints.maxWidth >= AppBreakpoints.desktop ? 3 : 2;
                                  return GridView.builder(
                                    padding: const EdgeInsets.fromLTRB(
                                      AppSpacing.sm,
                                      0,
                                      AppSpacing.sm,
                                      AppSpacing.xl,
                                    ),
                                    gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(
                                      crossAxisCount: cols,
                                      mainAxisSpacing: 4,
                                      crossAxisSpacing: 4,
                                      mainAxisExtent: 235,
                                    ),
                                    itemCount: _shipments.length,
                                    itemBuilder: (context, index) {
                                      final item = _shipments[index];
                                      return ShipmentCard(
                                        shipment: item,
                                        onTap: () => ShipmentDetailSheet.show(context, item),
                                      );
                                    },
                                  );
                                }
                                return ListView.builder(
                                  padding: const EdgeInsets.only(bottom: AppSpacing.xl),
                                  itemCount: _shipments.length,
                                  itemBuilder: (context, index) {
                                    final item = _shipments[index];
                                    return ShipmentCard(
                                      shipment: item,
                                      onTap: () => ShipmentDetailSheet.show(context, item),
                                    );
                                  },
                                );
                              },
                            ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _buildCounterCard(String title, String count, Color color) {
    final sem = AppSemanticColors.of(context);
    final textTheme = Theme.of(context).textTheme;

    return Expanded(
      child: Container(
        padding: const EdgeInsets.symmetric(vertical: 10, horizontal: 12),
        decoration: BoxDecoration(
          color: sem.cardBackground,
          borderRadius: BorderRadius.circular(AppSpacing.controlRadius),
          border: Border.all(color: sem.border),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              title,
              style: textTheme.labelSmall?.copyWith(color: sem.mutedText),
            ),
            const SizedBox(height: 3),
            Text(
              count,
              style: textTheme.titleLarge?.copyWith(color: color),
            ),
          ],
        ),
      ),
    );
  }
}
