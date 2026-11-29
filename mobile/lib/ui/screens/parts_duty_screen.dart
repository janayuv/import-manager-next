import 'dart:async';
import 'package:flutter/material.dart';
import '../../constants/app_colors.dart';
import '../../constants/app_design_system.dart';
import '../../database/db_helper.dart';
import '../../models/item_part.dart';
import '../../services/company_service.dart';
import '../widgets/app_state_view.dart';
import '../widgets/duty_breakdown_dialog.dart';
import '../widgets/part_duty_card.dart';
import '../widgets/company_switcher_badge.dart';

class PartsDutyScreen extends StatefulWidget {
  const PartsDutyScreen({super.key});

  @override
  State<PartsDutyScreen> createState() => _PartsDutyScreenState();
}

class _PartsDutyScreenState extends State<PartsDutyScreen> {
  List<ItemPart> _items = [];
  List<String> _categories = ['All'];
  String _selectedCategory = 'All';
  String _searchQuery = '';
  bool _loading = true;
  String? _errorMessage;
  late final TextEditingController _searchController;
  Timer? _debounceTimer;

  @override
  void initState() {
    super.initState();
    _searchController = TextEditingController();
    CompanyService.instance.addListener(_onCompanyChanged);
    _initData();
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
      _initData();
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
      _loadParts();
    });
  }

  Future<void> _initData() async {
    try {
      final cats = await DBHelper.instance.getPartCategories();
      if (mounted) {
        setState(() {
          _categories = ['All', ...cats];
        });
      }
    } catch (e) {
      debugPrint('Error loading categories: $e');
    }
    await _loadParts();
  }

  Future<void> _loadParts() async {
    setState(() {
      _loading = true;
      _errorMessage = null;
    });
    try {
      final list = await DBHelper.instance.getItemsParts(
        search: _searchQuery,
        category: _selectedCategory,
      );
      if (mounted) {
        setState(() {
          _items = list;
        });
      }
    } catch (e, st) {
      debugPrint('Error loading parts: $e\n$st');
      if (mounted) {
        setState(() {
          _errorMessage = 'Could not load parts & duty records.';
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
        title: const Text('Parts & Duty Structure'),
        actions: const [
          CompanySwitcherBadge(),
          SizedBox(width: 14),
        ],
      ),
      body: RefreshIndicator(
        onRefresh: _loadParts,
        child: Column(
          children: [
            // Search Bar for HS Code & Part No
            Padding(
              padding: const EdgeInsets.fromLTRB(AppSpacing.lg, AppSpacing.md, AppSpacing.lg, 6),
              child: TextField(
                controller: _searchController,
                onChanged: _onSearchChanged,
                decoration: InputDecoration(
                  hintText: 'Search by Part No, HSN Code, Description...',
                  prefixIcon: Icon(Icons.search, size: AppIconSizes.md, color: sem.mutedText),
                  suffixIcon: _searchQuery.isNotEmpty
                      ? IconButton(
                          tooltip: 'Clear search',
                          icon: const Icon(Icons.clear, size: AppIconSizes.md),
                          onPressed: () {
                            _debounceTimer?.cancel();
                            _searchController.clear();
                            setState(() => _searchQuery = '');
                            _loadParts();
                          },
                        )
                      : null,
                ),
              ),
            ),

            // Category Filter Pills
            if (_categories.length > 1) ...[
              SizedBox(
                height: 40,
                child: ListView.builder(
                  scrollDirection: Axis.horizontal,
                  padding: const EdgeInsets.symmetric(horizontal: AppSpacing.lg),
                  itemCount: _categories.length,
                  itemBuilder: (context, index) {
                    final cat = _categories[index];
                    final isSelected = _selectedCategory == cat;
                    return Padding(
                      padding: const EdgeInsets.only(right: AppSpacing.sm),
                      child: ChoiceChip(
                        label: Text(
                          cat,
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
                            setState(() => _selectedCategory = cat);
                            _loadParts();
                          }
                        },
                      ),
                    );
                  },
                ),
              ),
              const SizedBox(height: 6),
            ],

            // Parts List
            Expanded(
              child: _loading
                  ? const AppLoadingView(message: 'Loading parts & duty structure...')
                  : _errorMessage != null
                      ? AppErrorView(
                          title: 'Parts Load Error',
                          message: _errorMessage!,
                          onRetry: _loadParts,
                        )
                      : _items.isEmpty
                          ? const AppEmptyView(
                              icon: Icons.category_outlined,
                              title: 'No matching parts or HS codes found',
                              subtitle: 'Try selecting All categories or clearing the search.',
                            )
                          : ListView.builder(
                              padding: const EdgeInsets.only(bottom: AppSpacing.xl),
                              itemCount: _items.length,
                              itemBuilder: (context, index) {
                                final item = _items[index];
                                return PartDutyCard(
                                  item: item,
                                  onTap: () => DutyBreakdownDialog.show(context, item),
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
