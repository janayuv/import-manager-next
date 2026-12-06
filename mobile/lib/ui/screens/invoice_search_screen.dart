import 'dart:async';
import 'package:flutter/material.dart';
import '../../constants/app_colors.dart';
import '../../constants/app_design_system.dart';
import '../../database/db_helper.dart';
import '../../models/invoice.dart';
import '../../services/company_service.dart';
import '../widgets/app_state_view.dart';
import '../widgets/invoice_card.dart';
import '../widgets/invoice_detail_sheet.dart';
import '../widgets/company_switcher_badge.dart';

class InvoiceSearchScreen extends StatefulWidget {
  const InvoiceSearchScreen({super.key});

  @override
  State<InvoiceSearchScreen> createState() => _InvoiceSearchScreenState();
}

class _InvoiceSearchScreenState extends State<InvoiceSearchScreen> {
  static const int _pageSize = 50;

  List<Invoice> _invoices = [];
  bool _loading = true;
  bool _loadingMore = false;
  bool _hasMore = true;
  bool _dirty = false;
  int _requestGeneration = 0;
  String? _errorMessage;
  String _query = '';
  String _selectedStatus = 'All';
  int _lastDataVersion = -1;
  String _lastCompanyId = '';
  late final TextEditingController _searchController;
  late final ScrollController _scrollController;
  Timer? _debounceTimer;

  final List<String> _statuses = ['All', 'Finalized', 'Draft'];

  @override
  void initState() {
    super.initState();
    _searchController = TextEditingController();
    _scrollController = ScrollController()..addListener(_onScroll);
    CompanyService.instance.addListener(_onDataSourceChanged);
    DBHelper.instance.dataVersion.addListener(_onDataSourceChanged);
    _loadInvoices();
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
      _loadInvoices();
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
      _loadInvoices();
    }
  }

  void _onScroll() {
    if (_loading || _loadingMore || !_hasMore || !_scrollController.hasClients) return;
    final pos = _scrollController.position;
    if (pos.pixels >= pos.maxScrollExtent - 300) {
      _loadMoreInvoices();
    }
  }

  void _onSearchChanged(String val) {
    if ((_query.isEmpty && val.isNotEmpty) || (_query.isNotEmpty && val.isEmpty)) {
      setState(() => _query = val);
    } else {
      _query = val;
    }
    _debounceTimer?.cancel();
    _debounceTimer = Timer(const Duration(milliseconds: 250), () {
      if (!mounted) return;
      _loadInvoices();
    });
  }

  Future<void> _loadInvoices() async {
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
      final list = await DBHelper.instance.searchInvoices(
        query: _query,
        status: _selectedStatus,
        limit: _pageSize,
        offset: 0,
      );
      if (mounted && gen == _requestGeneration) {
        setState(() {
          _invoices = list;
          _hasMore = list.length >= _pageSize;
        });
      }
    } catch (e, st) {
      debugPrint('Error loading invoices: $e\n$st');
      if (mounted && gen == _requestGeneration) {
        setState(() {
          _errorMessage = 'Could not load invoices. Pull down or tap Retry.';
        });
      }
    } finally {
      if (mounted && gen == _requestGeneration) setState(() => _loading = false);
    }
  }

  Future<void> _loadMoreInvoices() async {
    final gen = _requestGeneration;
    setState(() => _loadingMore = true);
    try {
      final nextPage = await DBHelper.instance.searchInvoices(
        query: _query,
        status: _selectedStatus,
        limit: _pageSize,
        offset: _invoices.length,
      );
      if (mounted && gen == _requestGeneration) {
        setState(() {
          _invoices.addAll(nextPage);
          _hasMore = nextPage.length >= _pageSize;
        });
      }
    } catch (e) {
      debugPrint('Error loading more invoices: $e');
    } finally {
      if (mounted && gen == _requestGeneration) setState(() => _loadingMore = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final sem = AppSemanticColors.of(context);

    return Scaffold(
      appBar: AppBar(
        title: const Text('Invoice Search'),
        actions: const [
          CompanySwitcherBadge(),
          SizedBox(width: 14),
        ],
      ),
      body: RefreshIndicator(
        onRefresh: _loadInvoices,
        child: Column(
          children: [
            // Search Input
            Padding(
              padding: const EdgeInsets.fromLTRB(AppSpacing.lg, AppSpacing.md, AppSpacing.lg, 6),
              child: TextField(
                controller: _searchController,
                autofocus: false,
                onChanged: _onSearchChanged,
                decoration: InputDecoration(
                  hintText: 'Search by Invoice Number, Supplier...',
                  prefixIcon: Icon(Icons.search, size: AppIconSizes.md, color: sem.mutedText),
                  suffixIcon: _query.isNotEmpty
                      ? IconButton(
                          tooltip: 'Clear search',
                          icon: const Icon(Icons.clear, size: AppIconSizes.md),
                          onPressed: () {
                            _debounceTimer?.cancel();
                            _searchController.clear();
                            setState(() => _query = '');
                            _loadInvoices();
                          },
                        )
                      : null,
                ),
              ),
            ),

            // Status Filter Chips
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: AppSpacing.lg, vertical: AppSpacing.xs),
              child: Row(
                children: _statuses.map((st) {
                  final isSelected = _selectedStatus == st;
                  return Padding(
                    padding: const EdgeInsets.only(right: AppSpacing.sm),
                    child: ChoiceChip(
                      label: Text(
                        st,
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
                          setState(() => _selectedStatus = st);
                          _loadInvoices();
                        }
                      },
                    ),
                  );
                }).toList(),
              ),
            ),
            const SizedBox(height: 6),

            // Invoices List
            Expanded(
              child: _loading
                  ? const AppLoadingView(message: 'Searching invoices...')
                  : _errorMessage != null
                      ? AppErrorView(
                          title: 'Invoice Search Error',
                          message: _errorMessage!,
                          onRetry: _loadInvoices,
                        )
                      : _invoices.isEmpty
                          ? const AppEmptyView(
                              icon: Icons.search_off,
                              title: 'No invoices match your search',
                              subtitle: 'Adjust the status filter or try a different invoice number.',
                            )
                          : ListView.builder(
                              controller: _scrollController,
                              scrollCacheExtent: const ScrollCacheExtent.pixels(600),
                              padding: const EdgeInsets.only(bottom: AppSpacing.xl),
                              itemCount: _invoices.length + (_loadingMore ? 1 : 0),
                              itemBuilder: (context, index) {
                                if (index >= _invoices.length) {
                                  return const Padding(
                                    padding: EdgeInsets.all(16),
                                    child: Center(child: CircularProgressIndicator(strokeWidth: 2)),
                                  );
                                }
                                final inv = _invoices[index];
                                return RepaintBoundary(
                                  child: InvoiceCard(
                                    invoice: inv,
                                    onTap: () => InvoiceDetailSheet.show(context, inv),
                                  ),
                                );
                              },
                            ),
            ),
          ],
        ),
      ),
    );
  }
}
