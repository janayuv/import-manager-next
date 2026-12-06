import 'dart:convert';
import 'dart:io';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:import_manager_mobile/services/gdrive_service.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  setUp(() async {
    SharedPreferences.setMockInitialValues({});
  });

  test('GDriveService initializes without credentials by default', () async {
    final service = GDriveService();
    await service.init();

    expect(service.hasOAuthCredentials, isFalse);
    expect(service.effectiveClientId.isEmpty, isTrue);
    expect(service.effectiveClientSecret.isEmpty, isTrue);
    expect(service.effectiveRefreshToken.isEmpty, isTrue);
  });

  test('GDriveService supports secretless PKCE credentials and authorization URL', () async {
    final service = GDriveService();
    await service.init();

    await service.setClientCredentials(
      clientId: 'pkce_public_client_id',
      email: 'user@example.com',
    );
    await service.setRefreshToken('mock_refresh_token');

    expect(service.hasOAuthCredentials, isTrue);
    expect(service.effectiveClientId, equals('pkce_public_client_id'));
    expect(service.effectiveClientSecret, isEmpty);
    expect(service.effectiveRefreshToken, equals('mock_refresh_token'));
    expect(service.effectiveAccountEmail, equals('user@example.com'));
    expect(service.isAuthenticated, isTrue);

    final verifier = GDriveService.generateCodeVerifier();
    final authUri = await GDriveService.buildPkceAuthorizationUrl(
      clientId: 'pkce_public_client_id',
      redirectUri: 'com.importmanager:/oauth2redirect',
      codeVerifier: verifier,
    );
    expect(authUri.queryParameters['code_challenge_method'], equals('S256'));
    expect(authUri.queryParameters['code_challenge'], isNotEmpty);
    expect(authUri.queryParameters.containsKey('client_secret'), isFalse);
  });

  test('GDriveService token expiry detection', () async {
    final service = GDriveService();
    await service.init();
    await service.setClientCredentials(
      clientId: 'mock_client_id',
      clientSecret: 'mock_client_secret',
    );
    await service.setRefreshToken('mock_refresh_token');

    // With no expiry recorded, should report expired so it refreshes cleanly
    expect(service.isTokenExpired, isTrue);

    // Set a token expiring in 1 hour
    final futureExpiry = DateTime.now().millisecondsSinceEpoch + (3600 * 1000);
    await service.setAccessToken('test_token', expiryMs: futureExpiry);
    expect(service.isTokenExpired, isFalse);
    expect(service.currentToken, equals('test_token'));

    // Set a token expiring in 10 seconds (less than 60s buffer)
    final nearExpiry = DateTime.now().millisecondsSinceEpoch + 10000;
    await service.setAccessToken('expiring_token', expiryMs: nearExpiry);
    expect(service.isTokenExpired, isTrue);
  });

  test('GDriveService reset to default credentials', () async {
    final service = GDriveService();
    await service.init();

    await service.setRefreshToken('custom_refresh_token');
    expect(service.effectiveRefreshToken, equals('custom_refresh_token'));

    await service.resetToDefaultCredentials();
    expect(service.effectiveRefreshToken, equals(GDriveService.defaultRefreshToken));
  });

  test('signInWithBrowser completes loopback OAuth, exchanges code with clientSecret, and fetches user email', () async {
    final mockClient = MockClient((request) async {
      if (request.url.toString() == 'https://oauth2.googleapis.com/token') {
        expect(request.bodyFields['client_id'], equals('desktop_cid'));
        expect(request.bodyFields['client_secret'], equals('desktop_csec'));
        expect(request.bodyFields['code'], equals('auth_code_123'));
        expect(request.bodyFields['code_verifier'], isNotEmpty);
        return http.Response(
          json.encode({
            'access_token': 'at_live_1',
            'refresh_token': 'rt_live_1',
            'expires_in': 3600,
          }),
          200,
        );
      }
      if (request.url.toString() == 'https://www.googleapis.com/oauth2/v2/userinfo') {
        expect(request.headers['authorization'], equals('Bearer at_live_1'));
        return http.Response(json.encode({'email': 'owner@example.com'}), 200);
      }
      return http.Response('Not Found', 404);
    });

    final prevOverrides = HttpOverrides.current;
    HttpOverrides.global = null;
    addTearDown(() => HttpOverrides.global = prevOverrides);

    final service = GDriveService(httpClient: mockClient);
    await service.init();

    final email = await service.signInWithBrowser(
      clientId: 'desktop_cid',
      clientSecret: 'desktop_csec',
      urlOpener: (Uri authUri) async {
        final redirect = Uri.parse(authUri.queryParameters['redirect_uri']!);
        final state = authUri.queryParameters['state']!;
        final client = HttpClient();
        try {
          final req = await client.getUrl(
            redirect.replace(queryParameters: {'code': 'auth_code_123', 'state': state}),
          );
          final resp = await req.close();
          await resp.drain<void>();
          expect(resp.statusCode, equals(200));
          expect(resp.headers.value(HttpHeaders.connectionHeader), equals('close'));
        } finally {
          client.close(force: true);
        }
      },
    );

    expect(email, equals('owner@example.com'));
    expect(service.isAuthenticated, isTrue);
    expect(service.effectiveRefreshToken, equals('rt_live_1'));
    expect(service.effectiveAccountEmail, equals('owner@example.com'));
    expect(service.effectiveClientSecret, equals('desktop_csec'));
  });

  test('signInWithBrowser rejects mismatched OAuth state and closes listener cleanly', () async {
    final prevOverrides = HttpOverrides.current;
    HttpOverrides.global = null;
    addTearDown(() => HttpOverrides.global = prevOverrides);

    final service = GDriveService(httpClient: MockClient((_) async => http.Response('{}', 200)));
    await service.init();

    await expectLater(
      service.signInWithBrowser(
        clientId: 'desktop_cid',
        urlOpener: (Uri authUri) async {
          final redirect = Uri.parse(authUri.queryParameters['redirect_uri']!);
          final client = HttpClient();
          try {
            final req = await client.getUrl(
              redirect.replace(queryParameters: {'code': 'auth_code_123', 'state': 'wrong_state'}),
            );
            final resp = await req.close();
            await resp.drain<void>();
            expect(resp.statusCode, equals(400));
          } finally {
            client.close(force: true);
          }
        },
      ),
      throwsException,
    );
  });

  test('listBackups queries ImportManagerBackups folder first and falls back when absent', () async {
    bool folderFound = true;
    final mockClient = MockClient((request) async {
      final q = request.url.queryParameters['q'] ?? '';
      if (q.contains("name = 'ImportManagerBackups'")) {
        return http.Response(
          json.encode({
            'files': folderFound ? [{'id': 'folder_123', 'name': 'ImportManagerBackups'}] : [],
          }),
          200,
        );
      }
      if (q.contains("'folder_123' in parents")) {
        return http.Response(
          json.encode({
            'files': [
              {'id': 'f1', 'name': 'company_a_2026.imbk2', 'size': '1024', 'modifiedTime': '2026-12-01T10:00:00Z'},
              {'id': 'f2', 'name': 'notes.txt', 'size': '12', 'modifiedTime': '2026-12-01T09:00:00Z'},
            ],
          }),
          200,
        );
      }
      // Fallback query
      return http.Response(
        json.encode({
          'files': [
            {'id': 'f_fallback', 'name': 'import_manager_fallback.imbk2', 'size': '2048', 'modifiedTime': '2026-11-30T10:00:00Z'},
          ],
        }),
        200,
      );
    });

    final service = GDriveService(httpClient: mockClient);
    await service.init();
    await service.setAccessToken(
      'valid_token',
      expiryMs: DateTime.now().millisecondsSinceEpoch + 3600000,
    );

    final folderFiles = await service.listBackups();
    expect(folderFiles.length, equals(1));
    expect(folderFiles.first.id, equals('f1'));

    folderFound = false;
    final fallbackFiles = await service.listBackups();
    expect(fallbackFiles.length, equals(1));
    expect(fallbackFiles.first.id, equals('f_fallback'));
  });

  test('listBackups formats actionable Drive 403 error without stale project ID text', () async {
    final mockClient = MockClient((request) async {
      return http.Response(
        '{"error":{"code":403,"message":"Google Drive API has not been used in project..."}}',
        403,
      );
    });
    final service = GDriveService(httpClient: mockClient);
    await service.init();
    await service.setAccessToken(
      'valid_token',
      expiryMs: DateTime.now().millisecondsSinceEpoch + 3600000,
    );

    try {
      await service.listBackups();
      fail('Expected Drive 403 exception');
    } catch (e) {
      expect(e.toString(), contains('403'));
      expect(e.toString(), isNot(contains('874914396315')));
    }
  });

  test('signInWithBrowser escapes HTML in OAuth error callback page', () async {
    final prevOverrides = HttpOverrides.current;
    HttpOverrides.global = null;
    addTearDown(() => HttpOverrides.global = prevOverrides);

    final service = GDriveService(httpClient: MockClient((_) async => http.Response('{}', 200)));
    await service.init();

    await expectLater(
      service.signInWithBrowser(
        clientId: 'desktop_cid',
        urlOpener: (Uri authUri) async {
          final redirect = Uri.parse(authUri.queryParameters['redirect_uri']!);
          final client = HttpClient();
          try {
            final req = await client.getUrl(
              redirect.replace(queryParameters: {'error': '<script>alert(1)</script>'}),
            );
            final resp = await req.close();
            final htmlBody = await resp.transform(utf8.decoder).join();
            expect(resp.statusCode, equals(400));
            expect(htmlBody, isNot(contains('<script>alert(1)</script>')));
            expect(htmlBody, contains('&lt;script&gt;'));
          } finally {
            client.close(force: true);
          }
        },
      ),
      throwsException,
    );
  });

  test('exchangeAuthCodeWithPkce rejects token response missing drive scope', () async {
    final mockClient = MockClient((request) async {
      if (request.url.toString() == 'https://oauth2.googleapis.com/token') {
        return http.Response(
          json.encode({
            'access_token': 'at_no_drive',
            'refresh_token': 'rt_no_drive',
            'expires_in': 3600,
            'scope': 'https://www.googleapis.com/auth/userinfo.email',
          }),
          200,
        );
      }
      return http.Response('Not Found', 404);
    });
    final service = GDriveService(httpClient: mockClient);
    await service.init();

    await expectLater(
      service.exchangeAuthCodeWithPkce(
        clientId: 'desktop_cid',
        code: 'code_1',
        redirectUri: 'http://127.0.0.1:9999/callback',
        codeVerifier: 'verifier_1',
      ),
      throwsException,
    );
  });

  test('completeSignInFromCallbackInput completes active flow and validates state', () async {
    final mockClient = MockClient((request) async {
      if (request.url.toString() == 'https://oauth2.googleapis.com/token') {
        return http.Response(
          json.encode({
            'access_token': 'at_pasted',
            'refresh_token': 'rt_pasted',
            'expires_in': 3600,
            'scope': 'https://www.googleapis.com/auth/drive.readonly',
          }),
          200,
        );
      }
      if (request.url.toString() == 'https://www.googleapis.com/oauth2/v2/userinfo') {
        return http.Response(json.encode({'email': 'pasted@example.com'}), 200);
      }
      return http.Response('Not Found', 404);
    });

    final prevOverrides = HttpOverrides.current;
    HttpOverrides.global = null;
    addTearDown(() => HttpOverrides.global = prevOverrides);

    final service = GDriveService(httpClient: mockClient);
    await service.init();

    expect(
      () => service.completeSignInFromCallbackInput('http://127.0.0.1:1234/callback?code=c&state=s'),
      throwsException,
    );

    final email = await service.signInWithBrowser(
      clientId: 'desktop_cid',
      urlOpener: (Uri authUri) async {
        final redirect = Uri.parse(authUri.queryParameters['redirect_uri']!);
        final state = authUri.queryParameters['state']!;

        expect(
          () => service.completeSignInFromCallbackInput(
            redirect.replace(queryParameters: {'code': 'auth_manual', 'state': 'bad_state'}).toString(),
          ),
          throwsException,
        );

        service.completeSignInFromCallbackInput(
          redirect.replace(queryParameters: {'code': 'auth_manual', 'state': state}).toString(),
        );
      },
    );

    expect(email, equals('pasted@example.com'));
    expect(service.isAuthenticated, isTrue);
    expect(service.effectiveRefreshToken, equals('rt_pasted'));
  });
}
