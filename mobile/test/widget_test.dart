import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:sqflite_common_ffi/sqflite_ffi.dart';
import 'package:import_manager_mobile/constants/app_design_system.dart';
import 'package:import_manager_mobile/constants/app_theme.dart';
import 'package:import_manager_mobile/main.dart';
import 'package:import_manager_mobile/ui/screens/etd_eta_tracker_screen.dart';
import 'package:import_manager_mobile/ui/screens/invoice_search_screen.dart';
import 'package:import_manager_mobile/ui/screens/ldc_report_screen.dart';
import 'package:import_manager_mobile/ui/screens/main_navigation_shell.dart';
import 'package:import_manager_mobile/ui/screens/parts_duty_screen.dart';
import 'package:import_manager_mobile/ui/screens/sync_backup_screen.dart';
import 'package:import_manager_mobile/ui/screens/upcoming_shipments_screen.dart';
import 'package:import_manager_mobile/ui/widgets/app_state_view.dart';
import 'package:import_manager_mobile/ui/widgets/status_badge.dart';

void main() {
  setUpAll(() {
    sqfliteFfiInit();
    databaseFactory = databaseFactoryFfi;
  });

  testWidgets('App initialization test', (WidgetTester tester) async {
    await tester.pumpWidget(const ImportManagerMobileApp());
    await tester.pump(const Duration(milliseconds: 200));
    expect(find.text('Upcoming Shipments'), findsOneWidget);
  });

  testWidgets('Light and dark themes provide AppSemanticColors and contrast-safe StatusBadge',
      (WidgetTester tester) async {
    await tester.pumpWidget(
      MaterialApp(
        theme: AppTheme.lightTheme,
        darkTheme: AppTheme.darkTheme,
        themeMode: ThemeMode.light,
        home: Builder(
          builder: (context) {
            final sem = AppSemanticColors.of(context);
            return Scaffold(
              body: Column(
                children: [
                  Text('Muted', style: TextStyle(color: sem.mutedText)),
                  const StatusBadge(status: 'in-transit'),
                  const StatusBadge(status: 'delivered'),
                ],
              ),
            );
          },
        ),
      ),
    );

    expect(find.text('IN TRANSIT'), findsOneWidget);
    expect(find.text('DELIVERED'), findsOneWidget);
  });

  testWidgets('AppErrorView invokes retry callback and AppEmptyView renders message',
      (WidgetTester tester) async {
    var retried = false;
    await tester.pumpWidget(
      MaterialApp(
        theme: AppTheme.darkTheme,
        home: Scaffold(
          body: Column(
            children: [
              AppErrorView(
                message: 'Database read failed',
                onRetry: () => retried = true,
              ),
              const AppEmptyView(
                icon: Icons.inbox_outlined,
                title: 'No items',
              ),
            ],
          ),
        ),
      ),
    );

    expect(find.text('Database read failed'), findsOneWidget);
    expect(find.text('No items'), findsOneWidget);

    await tester.tap(find.text('Retry'));
    await tester.pump();
    expect(retried, isTrue);
  });

  testWidgets('MainNavigationShell switches between NavigationBar and NavigationRail by width',
      (WidgetTester tester) async {
    // Phone width (< 640) -> bottom NavigationBar
    tester.view.physicalSize = const Size(400, 800);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.resetPhysicalSize);

    await tester.pumpWidget(
      MaterialApp(
        theme: AppTheme.darkTheme,
        home: const MainNavigationShell(),
      ),
    );
    await tester.pump(const Duration(milliseconds: 100));
    expect(find.byType(NavigationBar), findsOneWidget);
    expect(find.byType(NavigationRail), findsNothing);

    // Tablet width (>= 640) -> NavigationRail
    tester.view.physicalSize = const Size(800, 900);
    await tester.pumpWidget(
      MaterialApp(
        theme: AppTheme.darkTheme,
        home: const MainNavigationShell(),
      ),
    );
    await tester.pump(const Duration(milliseconds: 100));
    expect(find.byType(NavigationRail), findsOneWidget);
    expect(find.byType(NavigationBar), findsNothing);
  });

  testWidgets('MainNavigationShell lazily mounts secondary tabs only when visited',
      (WidgetTester tester) async {
    tester.view.physicalSize = const Size(400, 800);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.resetPhysicalSize);

    await tester.pumpWidget(
      MaterialApp(
        theme: AppTheme.darkTheme,
        home: const MainNavigationShell(),
      ),
    );
    await tester.pump(const Duration(milliseconds: 100));

    expect(find.byType(UpcomingShipmentsScreen, skipOffstage: false), findsOneWidget);
    expect(find.byType(EtdEtaTrackerScreen, skipOffstage: false), findsNothing);
    expect(find.byType(PartsDutyScreen, skipOffstage: false), findsNothing);
    expect(find.byType(InvoiceSearchScreen, skipOffstage: false), findsNothing);
    expect(find.byType(LdcReportScreen, skipOffstage: false), findsNothing);

    await tester.tap(find.text('Parts & Duty'));
    await tester.pump(const Duration(milliseconds: 200));

    expect(find.byType(PartsDutyScreen, skipOffstage: false), findsOneWidget);
    expect(find.byType(LdcReportScreen, skipOffstage: false), findsNothing);
  });

  testWidgets('SyncBackupScreen shows App Updates card and Google Drive Sign-In controls',
      (WidgetTester tester) async {
    SharedPreferences.setMockInitialValues({});
    await tester.pumpWidget(
      MaterialApp(
        theme: AppTheme.darkTheme,
        home: const SyncBackupScreen(),
      ),
    );
    await tester.pump();
    await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 500)));
    await tester.pump(const Duration(milliseconds: 200));

    expect(find.text('App Updates'), findsOneWidget);
    expect(find.text('Check for Updates'), findsOneWidget);

    await tester.tap(find.byTooltip('Connection Settings'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 300));

    await tester.tap(find.text('Google Drive'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 300));

    expect(find.text('Sign in with Google'), findsOneWidget);
    expect(find.text('Copy Drive Config from PC (Wi-Fi)'), findsOneWidget);
    expect(find.text('OAuth Client ID'), findsOneWidget);
    expect(find.text('OAuth Client Secret'), findsOneWidget);
    expect(find.text('Test & Force Token Refresh'), findsNothing);
  });
}
