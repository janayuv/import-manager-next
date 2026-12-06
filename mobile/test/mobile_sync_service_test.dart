import 'dart:convert';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:import_manager_mobile/services/mobile_sync_service.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  setUp(() async {
    SharedPreferences.setMockInitialValues({});
  });

  test('MobileSyncService URL normalization tests', () {
    final service = MobileSyncService();

    expect(service.normalizeUrl('192.168.1.5'), equals('http://192.168.1.5:8766'));
    expect(service.normalizeUrl('http://192.168.1.5:8766/'), equals('http://192.168.1.5:8766'));
    expect(service.normalizeUrl('https://sync.example.com'), equals('https://sync.example.com'));
    expect(service.normalizeUrl(''), equals('http://127.0.0.1:8766'));
  });

  test('MobileSyncService initial state', () async {
    final service = MobileSyncService();
    await service.init();

    expect(service.isAuthenticated, isFalse);
    expect(service.effectiveEmail, isEmpty);
    expect(service.effectiveServerUrl, equals('http://192.168.1.100:8766'));
  });

  test('MobileSyncService remembers credentials after save', () async {
    SharedPreferences.setMockInitialValues({
      'direct_sync_server_url': 'http://192.168.1.20:8766',
      'direct_sync_email': 'test@gmail.com',
      'direct_sync_auth_token': 'token_xyz_123',
    });

    final service = MobileSyncService();
    await service.init();

    expect(service.isAuthenticated, isTrue);
    expect(service.effectiveEmail, equals('test@gmail.com'));
    expect(service.effectiveServerUrl, equals('http://192.168.1.20:8766'));

    await service.clearAuth();
    expect(service.isAuthenticated, isFalse);
  });

  test('MobileSyncService fetchDriveClientConfig parses clientId and clientSecret', () async {
    SharedPreferences.setMockInitialValues({
      'direct_sync_server_url': 'http://192.168.1.20:8766',
      'direct_sync_email': 'owner@example.com',
      'direct_sync_auth_token': 'token_abc',
    });

    final mockClient = MockClient((request) async {
      expect(request.url.toString(), equals('http://192.168.1.20:8766/api/mobile/gdrive/client-config'));
      expect(request.headers['authorization'], equals('Bearer token_abc'));
      return http.Response(
        json.encode({
          'clientId': '123-abc.apps.googleusercontent.com',
          'clientSecret': 'sec_xyz',
        }),
        200,
        headers: {'content-type': 'application/json'},
      );
    });

    final service = MobileSyncService(httpClient: mockClient);
    await service.init();

    final cfg = await service.fetchDriveClientConfig();
    expect(cfg['clientId'], equals('123-abc.apps.googleusercontent.com'));
    expect(cfg['clientSecret'], equals('sec_xyz'));
  });

  test('MobileSyncService reuses existing auth token before re-logging in with password', () async {
    SharedPreferences.setMockInitialValues({
      'direct_sync_server_url': 'http://192.168.1.20:8766',
      'direct_sync_email': 'owner@example.com',
      'direct_sync_auth_token': 'existing_valid_token',
    });

    int loginCalls = 0;
    final mockClient = MockClient((request) async {
      if (request.url.path == '/api/mobile/login') {
        loginCalls++;
        return http.Response(json.encode({'token': 'new_token'}), 200);
      }
      expect(request.headers['authorization'], equals('Bearer existing_valid_token'));
      return http.Response(
        json.encode({'clientId': 'cid', 'clientSecret': 'csec'}),
        200,
      );
    });

    final service = MobileSyncService(httpClient: mockClient);
    await service.init();

    final cfg = await service.fetchDriveClientConfig(
      serverUrl: 'http://192.168.1.20:8766',
      email: 'owner@example.com',
      password: 'maybe_wrong_passphrase',
    );
    expect(cfg['clientId'], equals('cid'));
    expect(loginCalls, equals(0));
  });
}
