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
  List<Invoice> _invoices = [];
  bool _loading = true;
  String? _errorMessage;
  String _query = '';
  String _selectedStatus = 'All';
  late final TextEditingController _searchController;
  Timer? _debounceTimer;

  final List<String> _statuses = ['All', 'Finalized', 'Draft'];

  @override
  void initState() {
    super.initState();
    _searchController = TextEditingController();
    CompanyService.instance.addListener(_onCompanyChanged);
    _loadInvoices();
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
      _loadInvoices();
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
    setState(() {
      _loading = true;
      _errorMessage = null;
    });
    try {
      final list = await DBHelper.instance.searchInvoices(
        query: _query,
        status: _selectedStatus,
      );
      if (mounted) {
        setState(() {
          _invoices = list;
        });
      }
    } catch (e, st) {
      debugPrint('Error loading invoices: $e\n$st');
      if (mounted) {
        setState(() {
          _errorMessage = 'Could not load invoices. Pull down or tap Retry.';
        });
      }
    } finally {
      if (mounted) setState(() => _loading = false);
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
                              padding: const EdgeInsets.only(bottom: AppSpacing.xl),
                              itemCount: _invoices.length,
                              itemBuilder: (context, index) {
                                final inv = _invoices[index];
                                return InvoiceCard(
                                  invoice: inv,
                                  onTap: () => InvoiceDetailSheet.show(context, inv),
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
