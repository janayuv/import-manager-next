import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'package:cryptography/cryptography.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:http/http.dart' as http;
import 'package:package_info_plus/package_info_plus.dart';
import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';
import 'package:url_launcher/url_launcher.dart';

class AppUpdateCheckResult {
  final String currentVersion;
  final String latestVersion;
  final bool updateAvailable;
  final String releaseName;
  final String releaseNotes;
  final String publishedAt;
  final String releaseUrl;
  final String downloadUrl;
  final String checksumUrl;
  final String expectedSha256;
  final String assetName;
  final int assetSize;
  final String checkedAt;
  final String repository;
  final String? error;

  const AppUpdateCheckResult({
    required this.currentVersion,
    required this.latestVersion,
    required this.updateAvailable,
    this.releaseName = '',
    this.releaseNotes = '',
    this.publishedAt = '',
    this.releaseUrl = '',
    this.downloadUrl = '',
    this.checksumUrl = '',
    this.expectedSha256 = '',
    this.assetName = '',
    this.assetSize = 0,
    this.checkedAt = '',
    this.repository = AppUpdateService.defaultRepository,
    this.error,
  });
}

class AppUpdateService {
  static final AppUpdateService instance = AppUpdateService();

  static const String defaultRepository = 'janayuv/import-manager-next';
  static const String _apiBaseUrl = 'https://api.github.com';
  static const MethodChannel _channel =
      MethodChannel('com.importmanager.app/updater');

  final http.Client _httpClient;
  final Future<Directory> Function()? _updatesDirProvider;
  final Future<String> Function()? _versionProvider;

  final ValueNotifier<AppUpdateCheckResult?> latestCheck =
      ValueNotifier<AppUpdateCheckResult?>(null);

  final Map<String, String> _cachedChecksums = <String, String>{};
  bool _startupChecked = false;

  AppUpdateService({
    http.Client? httpClient,
    Future<Directory> Function()? updatesDirProvider,
    Future<String> Function()? versionProvider,
  })  : _httpClient = httpClient ?? http.Client(),
        _updatesDirProvider = updatesDirProvider,
        _versionProvider = versionProvider;

  Future<String> getCurrentVersion() async {
    if (_versionProvider != null) {
      return await _versionProvider();
    }
    try {
      final info = await PackageInfo.fromPlatform();
      if (info.version.trim().isNotEmpty) {
        return info.version.trim();
      }
    } catch (_) {}
    return '2.10.14';
  }

  /// Compares two semantic version strings (stripping leading 'v'/'V', '-prerelease', and '+build').
  static int compareSemver(String v1, String v2) {
    String clean(String raw) {
      var s = raw.trim();
      if (s.startsWith('v') || s.startsWith('V')) {
        s = s.substring(1);
      }
      final idx = s.indexOf(RegExp(r'[-+]'));
      if (idx != -1) {
        s = s.substring(0, idx);
      }
      return s;
    }

    final parts1 = clean(v1).split('.');
    final parts2 = clean(v2).split('.');
    final maxLen = parts1.length > parts2.length ? parts1.length : parts2.length;

    for (int i = 0; i < maxLen; i++) {
      final n1 = i < parts1.length ? (int.tryParse(parts1[i]) ?? 0) : 0;
      final n2 = i < parts2.length ? (int.tryParse(parts2[i]) ?? 0) : 0;
      if (n1 > n2) return 1;
      if (n1 < n2) return -1;
    }
    return 0;
  }

  /// Validates that [rawUrl] is an HTTPS release asset URL belonging to [defaultRepository].
  static void validateDownloadUrl(String rawUrl) {
    _validateUpdateUrl(rawUrl, allowAssetCdn: false);
  }

  static void _validateRedirectUrl(String rawUrl) {
    _validateUpdateUrl(rawUrl, allowAssetCdn: true);
  }

  static void _validateUpdateUrl(String rawUrl, {required bool allowAssetCdn}) {
    final uri = Uri.tryParse(rawUrl.trim());
    if (uri == null || uri.host.isEmpty) {
      throw Exception('Invalid update URL');
    }
    if (uri.scheme.toLowerCase() != 'https') {
      throw Exception('Download URL must use HTTPS (got ${uri.scheme})');
    }
    if (uri.userInfo.isNotEmpty) {
      throw Exception('Download URL must not contain credentials');
    }

    final host = uri.host.toLowerCase();
    if (host == 'github.com') {
      if (!_isRepoReleaseAssetPath(uri.path)) {
        throw Exception(
          'Update URL is not a release asset of github.com/$defaultRepository',
        );
      }
      return;
    }
    if (allowAssetCdn && host.endsWith('.githubusercontent.com')) {
      return;
    }
    throw Exception(
      'Untrusted update host "$host" (only github.com/$defaultRepository release assets are allowed)',
    );
  }

  static bool _isRepoReleaseAssetPath(String rawPath) {
    if (rawPath.isEmpty || rawPath.contains('..')) return false;
    final prefix = '/${defaultRepository.toLowerCase()}/releases/download/';
    final lowerPath = rawPath.toLowerCase();
    if (!lowerPath.startsWith(prefix)) return false;
    final tail = lowerPath.substring(prefix.length).split('/');
    return tail.length == 2 && tail[0].isNotEmpty && tail[1].isNotEmpty;
  }

  static Map<String, String> parseSha256Sums(String rawBody) {
    final out = <String, String>{};
    for (final rawLine in const LineSplitter().convert(rawBody)) {
      final line = rawLine.replaceFirst('\ufeff', '').trim();
      if (line.isEmpty || line.startsWith('#')) continue;
      final fields = line.split(RegExp(r'\s+'));
      if (fields.length < 2) continue;
      final digest = fields[0].trim().toLowerCase();
      if (digest.length != 64 || !RegExp(r'^[0-9a-f]{64}$').hasMatch(digest)) {
        continue;
      }
      final name = p.basename(fields[1].replaceFirst(RegExp(r'^\*'), ''));
      if (name.isNotEmpty && name != '.') {
        out[name] = digest;
      }
    }
    return out;
  }

  Future<void> checkOnceOnStartup() async {
    if (_startupChecked) return;
    _startupChecked = true;
    try {
      await checkForUpdate();
    } catch (_) {}
  }

  Future<AppUpdateCheckResult> checkForUpdate() async {
    final now = DateTime.now().toUtc().toIso8601String();
    final currentVer = await getCurrentVersion();

    try {
      final uri = Uri.parse('$_apiBaseUrl/repos/$defaultRepository/releases/latest');
      final response = await _httpClient.get(
        uri,
        headers: {
          'Accept': 'application/vnd.github.v3+json',
          'User-Agent': 'ImportManager-Mobile/$currentVer',
        },
      ).timeout(const Duration(seconds: 15));

      if (response.statusCode == 404) {
        final res = AppUpdateCheckResult(
          currentVersion: currentVer,
          latestVersion: currentVer,
          updateAvailable: false,
          checkedAt: now,
          error: 'No releases found on GitHub repository $defaultRepository',
        );
        latestCheck.value = res;
        return res;
      }
      if (response.statusCode == 403) {
        final res = AppUpdateCheckResult(
          currentVersion: currentVer,
          latestVersion: currentVer,
          updateAvailable: false,
          checkedAt: now,
          error: 'GitHub API rate limit exceeded. Please try again later.',
        );
        latestCheck.value = res;
        return res;
      }
      if (response.statusCode < 200 || response.statusCode >= 300) {
        final res = AppUpdateCheckResult(
          currentVersion: currentVer,
          latestVersion: currentVer,
          updateAvailable: false,
          checkedAt: now,
          error: 'GitHub API returned status ${response.statusCode}',
        );
        latestCheck.value = res;
        return res;
      }

      final release = json.decode(response.body) as Map<String, dynamic>;
      final rawTag = release['tag_name']?.toString() ?? currentVer;
      final latestVer =
          rawTag.trim().replaceFirst(RegExp(r'^[vV]'), '');
      final assets = (release['assets'] as List? ?? [])
          .whereType<Map>()
          .map((e) => Map<String, dynamic>.from(e))
          .toList();

      final apkAsset = _selectBestApkAsset(assets);
      final checksumAsset = _selectChecksumAsset(assets);

      String downloadUrl = release['html_url']?.toString() ?? '';
      String assetName = 'Release Page';
      int assetSize = 0;
      String checksumUrl = '';
      String expectedSha256 = '';

      if (apkAsset != null) {
        downloadUrl = apkAsset['browser_download_url']?.toString() ?? downloadUrl;
        assetName = apkAsset['name']?.toString() ?? 'import-manager-mobile.apk';
        assetSize = (apkAsset['size'] as num?)?.toInt() ?? 0;

        if (checksumAsset != null) {
          checksumUrl = checksumAsset['browser_download_url']?.toString() ?? '';
          if (checksumUrl.isNotEmpty) {
            try {
              final sums = await _fetchSha256Sums(checksumUrl, currentVer);
              _cachedChecksums.addAll(sums);
              expectedSha256 = sums[assetName] ?? '';
            } catch (_) {}
          }
        }
      }

      final hasUpdate = compareSemver(latestVer, currentVer) > 0;
      final res = AppUpdateCheckResult(
        currentVersion: currentVer,
        latestVersion: latestVer,
        updateAvailable: hasUpdate,
        releaseName: release['name']?.toString() ?? '',
        releaseNotes: release['body']?.toString() ?? '',
        publishedAt: release['published_at']?.toString() ?? '',
        releaseUrl: release['html_url']?.toString() ??
            'https://github.com/$defaultRepository/releases',
        downloadUrl: downloadUrl,
        checksumUrl: checksumUrl,
        expectedSha256: expectedSha256,
        assetName: assetName,
        assetSize: assetSize,
        checkedAt: now,
      );
      latestCheck.value = res;
      return res;
    } catch (e) {
      final res = AppUpdateCheckResult(
        currentVersion: currentVer,
        latestVersion: currentVer,
        updateAvailable: false,
        checkedAt: now,
        error: 'Update check failed: ${e.toString().replaceAll('Exception: ', '')}',
      );
      latestCheck.value = res;
      return res;
    }
  }

  Map<String, dynamic>? _selectBestApkAsset(List<Map<String, dynamic>> assets) {
    for (final a in assets) {
      final name = (a['name']?.toString() ?? '').toLowerCase();
      if (name.endsWith('.apk') && name.contains('mobile')) {
        return a;
      }
    }
    for (final a in assets) {
      final name = (a['name']?.toString() ?? '').toLowerCase();
      if (name.endsWith('.apk')) {
        return a;
      }
    }
    return null;
  }

  Map<String, dynamic>? _selectChecksumAsset(List<Map<String, dynamic>> assets) {
    for (final a in assets) {
      final name = (a['name']?.toString() ?? '').trim().toLowerCase();
      if (name == 'sha256sums.txt') {
        return a;
      }
    }
    return null;
  }

  Future<Map<String, String>> _fetchSha256Sums(
    String checksumUrl,
    String currentVer,
  ) async {
    validateDownloadUrl(checksumUrl);
    final streamed = await _sendWithSafeRedirects(
      Uri.parse(checksumUrl),
      userAgent: 'ImportManager-Mobile/$currentVer',
    );
    final bodyBytes = await streamed.stream.toBytes();
    if (streamed.statusCode < 200 || streamed.statusCode >= 300) {
      throw Exception('Checksum download failed (${streamed.statusCode})');
    }
    return parseSha256Sums(utf8.decode(bodyBytes, allowMalformed: true));
  }

  Future<http.StreamedResponse> _sendWithSafeRedirects(
    Uri initialUri, {
    required String userAgent,
  }) async {
    Uri current = initialUri;
    for (int hop = 0; hop < 10; hop++) {
      final req = http.Request('GET', current);
      req.followRedirects = false;
      req.headers['User-Agent'] = userAgent;

      final resp = await _httpClient.send(req).timeout(const Duration(seconds: 60));
      if (resp.statusCode >= 300 && resp.statusCode < 400) {
        final location = resp.headers['location'];
        await resp.stream.drain<void>();
        if (location == null || location.isEmpty) {
          throw Exception('Redirect missing Location header');
        }
        final nextUri = current.resolve(location);
        _validateRedirectUrl(nextUri.toString());
        current = nextUri;
        continue;
      }
      return resp;
    }
    throw Exception('Too many redirects while downloading update');
  }

  Future<Directory> _resolveUpdatesDir() async {
    if (_updatesDirProvider != null) {
      final dir = await _updatesDirProvider();
      await dir.create(recursive: true);
      return dir;
    }
    final supportDir = await getApplicationSupportDirectory();
    final updatesDir = Directory(p.join(supportDir.path, 'updates'));
    await updatesDir.create(recursive: true);
    return updatesDir;
  }

  Future<String> _resolveExpectedSha256(
    AppUpdateCheckResult result,
    String cleanAssetName,
  ) async {
    if (result.expectedSha256.trim().isNotEmpty) {
      return result.expectedSha256.trim().toLowerCase();
    }
    final cached = _cachedChecksums[cleanAssetName];
    if (cached != null && cached.isNotEmpty) {
      return cached;
    }
    final uri = Uri.parse(result.downloadUrl);
    final dirPath = uri.path.substring(0, uri.path.lastIndexOf('/') + 1);
    final sumsUri = uri.replace(path: '${dirPath}SHA256SUMS.txt', query: '', fragment: '');
    final sums = await _fetchSha256Sums(sumsUri.toString(), result.currentVersion);
    _cachedChecksums.addAll(sums);
    final match = sums[cleanAssetName];
    if (match == null || match.isEmpty) {
      throw Exception('SHA256SUMS.txt does not contain checksum for "$cleanAssetName"');
    }
    return match;
  }

  Future<String> downloadUpdate(
    AppUpdateCheckResult result, {
    void Function(double progress)? onProgress,
  }) async {
    if (result.downloadUrl.trim().isEmpty) {
      throw Exception('No APK download URL found in release.');
    }
    validateDownloadUrl(result.downloadUrl);

    var cleanName = p.basename(result.assetName);
    if (cleanName.isEmpty || cleanName == '.' || cleanName == '/') {
      cleanName = 'import-manager-mobile.apk';
    }

    final expectedHex = await _resolveExpectedSha256(result, cleanName);
    final updatesDir = await _resolveUpdatesDir();
    final destPath = p.join(updatesDir.path, cleanName);
    final tempPath = '$destPath.download';
    final tempFile = File(tempPath);

    final resp = await _sendWithSafeRedirects(
      Uri.parse(result.downloadUrl),
      userAgent: 'ImportManager-Mobile/${result.currentVersion}',
    );
    if (resp.statusCode < 200 || resp.statusCode >= 300) {
      await resp.stream.drain<void>();
      throw Exception('APK download failed with status ${resp.statusCode}');
    }

    final totalBytes = resp.contentLength ?? result.assetSize;
    int received = 0;
    final hashSink = Sha256().newHashSink();
    final fileSink = tempFile.openWrite();

    try {
      await for (final chunk in resp.stream) {
        fileSink.add(chunk);
        hashSink.add(chunk);
        received += chunk.length;
        if (onProgress != null && totalBytes > 0) {
          onProgress((received / totalBytes).clamp(0.0, 1.0));
        }
      }
      await fileSink.flush();
      await fileSink.close();
      hashSink.close();

      final digest = await hashSink.hash();
      final actualHex = digest.bytes
          .map((b) => b.toRadixString(16).padLeft(2, '0'))
          .join()
          .toLowerCase();

      if (actualHex != expectedHex) {
        throw Exception(
          'APK integrity check failed: expected $expectedHex, got $actualHex',
        );
      }

      onProgress?.call(1.0);
      final destFile = File(destPath);
      if (await destFile.exists()) {
        await destFile.delete();
      }
      await tempFile.rename(destPath);
      return destPath;
    } catch (e) {
      try {
        await fileSink.close();
      } catch (_) {}
      try {
        if (await tempFile.exists()) await tempFile.delete();
      } catch (_) {}
      rethrow;
    }
  }

  Future<void> installApk(String filePath, {String? fallbackReleaseUrl}) async {
    if (!Platform.isAndroid) {
      final url = fallbackReleaseUrl ?? 'https://github.com/$defaultRepository/releases';
      await openReleasePage(url);
      return;
    }

    final canInstall =
        await _channel.invokeMethod<bool>('canRequestPackageInstalls') ?? false;
    if (!canInstall) {
      await _channel.invokeMethod<bool>('openUnknownAppSourcesSettings');
      throw Exception(
        'Please allow "Install unknown apps" for Import Tracker in Android Settings, then tap Install Now again.',
      );
    }

    await _channel.invokeMethod<bool>('installApk', {'path': filePath});
  }

  Future<void> openReleasePage(String url) async {
    final uri = Uri.parse(
      url.isNotEmpty ? url : 'https://github.com/$defaultRepository/releases',
    );
    await launchUrl(uri, mode: LaunchMode.externalApplication);
  }
}
