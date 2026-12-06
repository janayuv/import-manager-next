import 'dart:convert';
import 'dart:io';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:path/path.dart' as p;
import 'package:shared_preferences/shared_preferences.dart';
import 'package:sqflite_common_ffi/sqflite_ffi.dart';
import 'package:import_manager_mobile/database/db_helper.dart';
import 'package:import_manager_mobile/services/sync_service.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  late Directory isolatedDbDir;

  setUpAll(() async {
    sqfliteFfiInit();
    databaseFactory = databaseFactoryFfi;
    isolatedDbDir = await Directory.systemTemp.createTemp('db_opt_test_');
    await databaseFactoryFfi.setDatabasesPath(isolatedDbDir.path);
  });

  tearDownAll(() async {
    try {
      await DBHelper.instance.closeForTest();
    } catch (_) {}
    if (await isolatedDbDir.exists()) {
      try {
        await isolatedDbDir.delete(recursive: true);
      } catch (_) {}
    }
  });

  test('Database indexes and performance PRAGMAs initialization', () async {
    final db = await DBHelper.instance.database;
    expect(db.isOpen, isTrue);

    // Verify performance indexes exist
    final indexRows = await db.rawQuery(
      "SELECT name FROM sqlite_master WHERE type='index' AND name LIKE 'idx_mob_%'",
    );
    final indexNames = indexRows.map((r) => r['name'] as String).toSet();

    expect(indexNames.contains('idx_mob_shipments_status'), isTrue);
    expect(indexNames.contains('idx_mob_shipments_inv'), isTrue);
    expect(indexNames.contains('idx_mob_items_part'), isTrue);
    expect(indexNames.contains('idx_mob_items_desc'), isTrue);
    expect(indexNames.contains('idx_mob_invoices_shipment'), isTrue);
    expect(indexNames.contains('idx_mob_inv_lines_inv'), isTrue);
    expect(indexNames.contains('idx_mob_shipments_eta'), isTrue);
    expect(indexNames.contains('idx_mob_boe_calc_deleted'), isTrue);

    // Verify PRAGMA optimize runs cleanly
    await DBHelper.instance.optimizeDatabase();
  });

  test('replaceDatabaseWithFile rejects corrupt or incomplete SQLite files and preserves active DB', () async {
    await DBHelper.instance.database;
    final countsBefore = await DBHelper.instance.getRecordCounts();
    final versionBefore = DBHelper.instance.dataVersion.value;

    final tempDir = await Directory.systemTemp.createTemp('db_restore_bad_');
    addTearDown(() async {
      if (await tempDir.exists()) await tempDir.delete(recursive: true);
    });

    // 1. Non-SQLite corrupt bytes
    final corruptFile = File(p.join(tempDir.path, 'corrupt.db'));
    await corruptFile.writeAsBytes([1, 2, 3, 4, 5, 6]);
    await expectLater(
      DBHelper.instance.replaceDatabaseWithFile(corruptFile.path),
      throwsException,
    );

    // 2. Valid SQLite database missing required Import Manager tables
    final emptyDbPath = p.join(tempDir.path, 'empty.db');
    final emptyDb = await openDatabase(emptyDbPath);
    await emptyDb.execute('CREATE TABLE unrelated (id INTEGER PRIMARY KEY);');
    await emptyDb.close();
    await expectLater(
      DBHelper.instance.replaceDatabaseWithFile(emptyDbPath),
      throwsException,
    );

    final countsAfter = await DBHelper.instance.getRecordCounts();
    expect(countsAfter, equals(countsBefore));
    expect(DBHelper.instance.dataVersion.value, equals(versionBefore));
  });

  test('replaceDatabaseWithFile increments dataVersion and cleans rollback on valid swap', () async {
    final db = await DBHelper.instance.database;
    final versionBefore = DBHelper.instance.dataVersion.value;

    final tempDir = await Directory.systemTemp.createTemp('db_restore_ok_');
    addTearDown(() async {
      if (await tempDir.exists()) await tempDir.delete(recursive: true);
    });

    final validCopyPath = p.join(tempDir.path, 'valid_backup.db');
    await db.rawQuery('PRAGMA wal_checkpoint(TRUNCATE);');
    final dbDir = await getDatabasesPath();
    final activePath = p.join(dbDir, DBHelper.instance.activeDbFileName);
    await File(activePath).copy(validCopyPath);

    await DBHelper.instance.replaceDatabaseWithFile(validCopyPath);

    expect(DBHelper.instance.dataVersion.value, equals(versionBefore + 1));
    expect(await File('$activePath.rollback').exists(), isFalse);
  });

  test('Paginated queries respect limit/offset and getUpcomingShipmentCounts matches full totals', () async {
    final allShipments = await DBHelper.instance.getUpcomingShipments();
    final counts = await DBHelper.instance.getUpcomingShipmentCounts();
    expect(counts['total'], equals(allShipments.length));
    expect(
      counts['inTransit'],
      equals(allShipments.where((s) => s.status.toLowerCase() == 'in-transit').length),
    );
    expect(
      counts['customs'],
      equals(allShipments.where((s) => s.status.toLowerCase() == 'customs-clearance').length),
    );

    if (allShipments.length >= 3) {
      final page1 = await DBHelper.instance.getUpcomingShipments(limit: 2, offset: 0);
      final page2 = await DBHelper.instance.getUpcomingShipments(limit: 2, offset: 2);
      expect(page1.length, equals(2));
      expect(page1.map((e) => e.id).toList(), equals(allShipments.take(2).map((e) => e.id).toList()));
      expect(page2.first.id, equals(allShipments[2].id));
    }

    final allParts = await DBHelper.instance.getItemsParts();
    if (allParts.length >= 3) {
      final partSlice = await DBHelper.instance.getItemsParts(limit: 2, offset: 1);
      expect(partSlice.length, equals(2));
      expect(partSlice.map((e) => e.id).toList(), equals(allParts.skip(1).take(2).map((e) => e.id).toList()));
    }

    final allInvoices = await DBHelper.instance.searchInvoices();
    if (allInvoices.length >= 2) {
      final invSlice = await DBHelper.instance.searchInvoices(limit: 2, offset: 0);
      expect(invSlice.length, equals(2));
      expect(invSlice.map((e) => e.id).toList(), equals(allInvoices.take(2).map((e) => e.id).toList()));
    }

    final allEtdEta = await DBHelper.instance.getShipmentsWithEtdEta();
    if (allEtdEta.length >= 2) {
      final etdSlice = await DBHelper.instance.getShipmentsWithEtdEta(limit: 2, offset: 0);
      expect(etdSlice.length, equals(2));
      expect(etdSlice.map((e) => e.id).toList(), equals(allEtdEta.take(2).map((e) => e.id).toList()));
    }
  });

  test('replaceDatabaseWithFile restores rollback when schema initialization fails', () async {
    await DBHelper.instance.database;
    final countsBefore = await DBHelper.instance.getRecordCounts();
    final versionBefore = DBHelper.instance.dataVersion.value;

    final tempDir = await Directory.systemTemp.createTemp('db_rollback_test_');
    addTearDown(() async {
      if (await tempDir.exists()) await tempDir.delete(recursive: true);
    });

    // Valid SQLite with all 4 required table names, but shipments lacks deleted_at so _ensureIndexes fails.
    final badSchemaPath = p.join(tempDir.path, 'bad_schema.db');
    final badDb = await databaseFactoryFfi.openDatabase(badSchemaPath);
    await badDb.execute('CREATE TABLE shipments (id TEXT PRIMARY KEY);');
    await badDb.execute('CREATE TABLE suppliers (id TEXT PRIMARY KEY);');
    await badDb.execute('CREATE TABLE items (id TEXT PRIMARY KEY);');
    await badDb.execute('CREATE TABLE invoices (id TEXT PRIMARY KEY);');
    await badDb.close();

    await expectLater(
      DBHelper.instance.replaceDatabaseWithFile(badSchemaPath),
      throwsException,
    );

    final countsAfter = await DBHelper.instance.getRecordCounts();
    expect(countsAfter, equals(countsBefore));
    expect(DBHelper.instance.dataVersion.value, equals(versionBefore));
    final dbDir = await getDatabasesPath();
    final activePath = p.join(dbDir, DBHelper.instance.activeDbFileName);
    expect(await File('$activePath.rollback').exists(), isFalse);
  });

  test('SyncService.restoreFromBytes cleans up decrypted staging file when restore fails', () async {
    SharedPreferences.setMockInitialValues({});
    final mockTempDir = await Directory.systemTemp.createTemp('sync_staging_test_');
    const channel = MethodChannel('plugins.flutter.io/path_provider');
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(channel, (call) async {
      if (call.method == 'getTemporaryDirectory') {
        return mockTempDir.path;
      }
      return mockTempDir.path;
    });
    addTearDown(() async {
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
          .setMockMethodCallHandler(channel, null);
      if (await mockTempDir.exists()) {
        await mockTempDir.delete(recursive: true);
      }
    });

    final fakeSqlite = Uint8List.fromList(utf8.encode('SQLite format 3\x00_corrupt_body'));
    await expectLater(
      SyncService.instance.restoreFromBytes(fakeSqlite, 'corrupt.db'),
      throwsException,
    );

    final leftover = mockTempDir
        .listSync()
        .whereType<File>()
        .where((f) => p.basename(f.path).startsWith('restored_staging_'))
        .toList();
    expect(leftover, isEmpty);
  });
}
