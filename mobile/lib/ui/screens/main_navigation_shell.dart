import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import '../../constants/app_design_system.dart';
import '../../services/app_update_service.dart';
import 'upcoming_shipments_screen.dart';
import 'etd_eta_tracker_screen.dart';
import 'parts_duty_screen.dart';
import 'invoice_search_screen.dart';
import 'ldc_report_screen.dart';
import 'sync_backup_screen.dart';

class MainNavigationShell extends StatefulWidget {
  const MainNavigationShell({super.key});

  @override
  State<MainNavigationShell> createState() => _MainNavigationShellState();
}

class _NavTarget {
  final String label;
  final IconData icon;
  final IconData selectedIcon;

  const _NavTarget({
    required this.label,
    required this.icon,
    required this.selectedIcon,
  });
}

class _MainNavigationShellState extends State<MainNavigationShell> {
  int _currentIndex = 0;
  final Set<int> _visitedTabs = <int>{0};

  @override
  void initState() {
    super.initState();
    AppUpdateService.instance.checkOnceOnStartup();
  }

  static const List<_NavTarget> _destinations = [
    _NavTarget(
      label: 'Shipments',
      icon: Icons.local_shipping_outlined,
      selectedIcon: Icons.local_shipping,
    ),
    _NavTarget(
      label: 'ETD - ETA',
      icon: Icons.av_timer_outlined,
      selectedIcon: Icons.av_timer,
    ),
    _NavTarget(
      label: 'Parts & Duty',
      icon: Icons.category_outlined,
      selectedIcon: Icons.category,
    ),
    _NavTarget(
      label: 'Invoices',
      icon: Icons.receipt_long_outlined,
      selectedIcon: Icons.receipt_long,
    ),
    _NavTarget(
      label: 'LDC View',
      icon: Icons.pie_chart_outline,
      selectedIcon: Icons.pie_chart,
    ),
    _NavTarget(
      label: 'Sync',
      icon: Icons.cloud_sync_outlined,
      selectedIcon: Icons.cloud_sync,
    ),
  ];

  Widget _buildTabScreen(int index) {
    if (!_visitedTabs.contains(index)) {
      return const SizedBox.shrink();
    }
    final Widget screen;
    switch (index) {
      case 0:
        screen = const UpcomingShipmentsScreen();
        break;
      case 1:
        screen = const EtdEtaTrackerScreen();
        break;
      case 2:
        screen = const PartsDutyScreen();
        break;
      case 3:
        screen = const InvoiceSearchScreen();
        break;
      case 4:
        screen = const LdcReportScreen();
        break;
      default:
        return const SizedBox.shrink();
    }
    return TickerMode(
      enabled: index == _currentIndex,
      child: screen,
    );
  }

  Widget _buildNavIcon(int index, IconData iconData) {
    final icon = Icon(iconData, size: AppIconSizes.lg);
    if (index != 5) return icon;
    return ValueListenableBuilder<AppUpdateCheckResult?>(
      valueListenable: AppUpdateService.instance.latestCheck,
      builder: (context, res, child) {
        final hasUpdate = res?.updateAvailable == true;
        return Badge(
          isLabelVisible: hasUpdate,
          smallSize: 8,
          child: child,
        );
      },
      child: icon,
    );
  }

  void _onSelectIndex(int index) {
    HapticFeedback.selectionClick();
    if (index == 5) {
      Navigator.push(
        context,
        MaterialPageRoute(builder: (_) => const SyncBackupScreen()),
      );
      return;
    }
    if (_currentIndex == index) return;
    setState(() {
      _visitedTabs.add(index);
      _currentIndex = index;
    });
  }

  @override
  Widget build(BuildContext context) {
    return LayoutBuilder(
      builder: (context, constraints) {
        final isTabletOrDesktop = constraints.maxWidth >= AppBreakpoints.tablet;
        final isWideDesktop = constraints.maxWidth >= AppBreakpoints.desktop;
        final content = IndexedStack(
          index: _currentIndex,
          children: List<Widget>.generate(5, _buildTabScreen),
        );

        if (isTabletOrDesktop) {
          return Scaffold(
            body: Row(
              children: [
                NavigationRail(
                  extended: isWideDesktop,
                  selectedIndex: _currentIndex,
                  onDestinationSelected: _onSelectIndex,
                  labelType: isWideDesktop
                      ? NavigationRailLabelType.none
                      : NavigationRailLabelType.all,
                  destinations: _destinations.asMap().entries.map((entry) {
                    final idx = entry.key;
                    final d = entry.value;
                    return NavigationRailDestination(
                      icon: _buildNavIcon(idx, d.icon),
                      selectedIcon: _buildNavIcon(idx, d.selectedIcon),
                      label: Text(d.label),
                    );
                  }).toList(),
                ),
                const VerticalDivider(width: 1, thickness: 1),
                Expanded(child: content),
              ],
            ),
          );
        }

        return Scaffold(
          body: content,
          bottomNavigationBar: NavigationBar(
            selectedIndex: _currentIndex,
            onDestinationSelected: _onSelectIndex,
            destinations: _destinations.asMap().entries.map((entry) {
              final idx = entry.key;
              final d = entry.value;
              return NavigationDestination(
                icon: _buildNavIcon(idx, d.icon),
                selectedIcon: _buildNavIcon(idx, d.selectedIcon),
                label: d.label,
              );
            }).toList(),
          ),
        );
      },
    );
  }
}
