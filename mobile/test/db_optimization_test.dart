import 'dart:io';
import 'package:flutter_test/flutter_test.dart';
import 'package:path/path.dart' as p;
import 'package:sqflite_common_ffi/sqflite_ffi.dart';
import 'package:import_manager_mobile/database/db_helper.dart';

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
}
