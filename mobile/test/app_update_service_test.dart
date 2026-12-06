import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';
import 'package:cryptography/cryptography.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:import_manager_mobile/services/app_update_service.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  test('compareSemver handles v-prefixes, +build numbers, and prerelease tags', () {
    expect(AppUpdateService.compareSemver('2.10.14', '2.10.13'), greaterThan(0));
    expect(AppUpdateService.compareSemver('v2.10.14', '2.10.14+5'), equals(0));
    expect(AppUpdateService.compareSemver('2.10.14-rc.1', '2.10.14'), equals(0));
    expect(AppUpdateService.compareSemver('2.9.9', '2.10.0'), lessThan(0));
  });

  test('validateDownloadUrl restricts to janayuv/import-manager-next HTTPS release assets', () {
    expect(
      () => AppUpdateService.validateDownloadUrl(
        'https://github.com/janayuv/import-manager-next/releases/download/v2.10.14/import-manager-mobile.apk',
      ),
      returnsNormally,
    );
    expect(
      () => AppUpdateService.validateDownloadUrl(
        'http://github.com/janayuv/import-manager-next/releases/download/v2.10.14/import-manager-mobile.apk',
      ),
      throwsException,
    );
    expect(
      () => AppUpdateService.validateDownloadUrl(
        'https://github.com/other/repo/releases/download/v2.10.14/import-manager-mobile.apk',
      ),
      throwsException,
    );
    expect(
      () => AppUpdateService.validateDownloadUrl(
        'https://evil.example.com/import-manager-mobile.apk',
      ),
      throwsException,
    );
  });

  test('checkForUpdate selects APK asset and matches SHA256SUMS.txt', () async {
    const expectedHash =
        'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa';
    final mockClient = MockClient((request) async {
      if (request.url.toString() ==
          'https://api.github.com/repos/janayuv/import-manager-next/releases/latest') {
        return http.Response(
          json.encode({
            'tag_name': 'v2.10.15',
            'name': 'Release v2.10.15',
            'body': '- Faster mobile UI\n- Google Drive OAuth fix',
            'published_at': '2026-12-06T10:00:00Z',
            'html_url': 'https://github.com/janayuv/import-manager-next/releases/tag/v2.10.15',
            'assets': [
              {
                'name': 'import-manager-installer.exe',
                'size': 25000000,
                'browser_download_url':
                    'https://github.com/janayuv/import-manager-next/releases/download/v2.10.15/import-manager-installer.exe',
              },
              {
                'name': 'import-manager-mobile.apk',
                'size': 18500000,
                'browser_download_url':
                    'https://github.com/janayuv/import-manager-next/releases/download/v2.10.15/import-manager-mobile.apk',
              },
              {
                'name': 'SHA256SUMS.txt',
                'size': 256,
                'browser_download_url':
                    'https://github.com/janayuv/import-manager-next/releases/download/v2.10.15/SHA256SUMS.txt',
              },
            ],
          }),
          200,
        );
      }
      if (request.url.toString().endsWith('/SHA256SUMS.txt')) {
        return http.Response(
          '\ufeff$expectedHash  import-manager-mobile.apk\n',
          200,
          headers: {'content-type': 'text/plain; charset=utf-8'},
        );
      }
      return http.Response('Not Found', 404);
    });

    final service = AppUpdateService(
      httpClient: mockClient,
      versionProvider: () async => '2.10.14',
    );

    final result = await service.checkForUpdate();
    expect(result.error, isNull);
    expect(result.updateAvailable, isTrue);
    expect(result.currentVersion, equals('2.10.14'));
    expect(result.latestVersion, equals('2.10.15'));
    expect(result.assetName, equals('import-manager-mobile.apk'));
    expect(result.expectedSha256, equals(expectedHash));
  });

  test('downloadUpdate verifies SHA-256 and cleans up temp file on mismatch', () async {
    final payloadBytes = Uint8List.fromList(utf8.encode('APK_BINARY_CONTENT'));
    final actualDigest = await Sha256().hash(payloadBytes);
    final actualHex = actualDigest.bytes
        .map((b) => b.toRadixString(16).padLeft(2, '0'))
        .join();

    final tempDir = await Directory.systemTemp.createTemp('apk_update_test_');
    addTearDown(() async {
      if (await tempDir.exists()) await tempDir.delete(recursive: true);
    });

    final mockClient = MockClient.streaming((request, bodyStream) async {
      return http.StreamedResponse(
        Stream.value(payloadBytes),
        200,
        contentLength: payloadBytes.length,
      );
    });

    final service = AppUpdateService(
      httpClient: mockClient,
      updatesDirProvider: () async => tempDir,
      versionProvider: () async => '2.10.14',
    );

    // 1. Valid checksum succeeds
    final validResult = AppUpdateCheckResult(
      currentVersion: '2.10.14',
      latestVersion: '2.10.15',
      updateAvailable: true,
      assetName: 'import-manager-mobile.apk',
      downloadUrl:
          'https://github.com/janayuv/import-manager-next/releases/download/v2.10.15/import-manager-mobile.apk',
      expectedSha256: actualHex,
    );

    final progressValues = <double>[];
    final savedPath = await service.downloadUpdate(
      validResult,
      onProgress: progressValues.add,
    );
    expect(await File(savedPath).exists(), isTrue);
    expect(progressValues.isNotEmpty, isTrue);
    expect(progressValues.last, equals(1.0));

    // 2. Mismatched checksum throws and cleans up .download temp file
    final badResult = AppUpdateCheckResult(
      currentVersion: '2.10.14',
      latestVersion: '2.10.15',
      updateAvailable: true,
      assetName: 'bad-mobile.apk',
      downloadUrl:
          'https://github.com/janayuv/import-manager-next/releases/download/v2.10.15/bad-mobile.apk',
      expectedSha256: '0' * 64,
    );

    await expectLater(
      service.downloadUpdate(badResult),
      throwsException,
    );
    expect(await File('${tempDir.path}/bad-mobile.apk').exists(), isFalse);
    expect(await File('${tempDir.path}/bad-mobile.apk.download').exists(), isFalse);
  });

  test('checkForUpdate keeps downloadUrl empty when release has no APK asset', () async {
    final mockClient = MockClient((request) async {
      return http.Response(
        json.encode({
          'tag_name': 'v2.10.15',
          'name': 'Desktop-only release',
          'html_url': 'https://github.com/janayuv/import-manager-next/releases/tag/v2.10.15',
          'assets': [
            {
              'name': 'import-manager-installer.exe',
              'size': 25000000,
              'browser_download_url':
                  'https://github.com/janayuv/import-manager-next/releases/download/v2.10.15/import-manager-installer.exe',
            },
          ],
        }),
        200,
      );
    });

    final service = AppUpdateService(
      httpClient: mockClient,
      versionProvider: () async => '2.10.14',
    );

    final result = await service.checkForUpdate();
    expect(result.updateAvailable, isTrue);
    expect(result.downloadUrl, isEmpty);
    expect(result.releaseUrl,
        equals('https://github.com/janayuv/import-manager-next/releases/tag/v2.10.15'));
  });
}
