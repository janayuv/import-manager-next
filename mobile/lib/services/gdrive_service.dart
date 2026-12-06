import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';
import 'package:cryptography/cryptography.dart';
import 'package:flutter/services.dart';
import 'package:http/http.dart' as http;
import 'package:shared_preferences/shared_preferences.dart';
import 'package:url_launcher/url_launcher.dart';
import '../models/sync_status.dart';

class GDriveService {
  static const String _tokenPrefKey = 'gdrive_access_token';
  static const String _refreshTokenPrefKey = 'gdrive_refresh_token';
  static const String _tokenExpiryPrefKey = 'gdrive_token_expiry_ms';
  static const String _clientIdPrefKey = 'gdrive_client_id';
  static const String _clientSecretPrefKey = 'gdrive_client_secret';
  static const String _accountEmailPrefKey = 'gdrive_account_email';

  static const String defaultBackupFolderName = 'ImportManagerBackups';
  static const String defaultOAuthScopes =
      'https://www.googleapis.com/auth/drive.readonly https://www.googleapis.com/auth/userinfo.email';

  // Only non-secret public OAuth client ID may be supplied at build time;
  // client secrets and refresh tokens must never be embedded into APKs.
  static const String defaultClientId =
      String.fromEnvironment('GDRIVE_CLIENT_ID', defaultValue: '');
  static const String defaultClientSecret = '';
  static const String defaultRefreshToken = '';
  static const String defaultAccountEmail = '';

  final http.Client _httpClient;
  String? _accessToken;
  String? _refreshToken;
  int? _tokenExpiryEpochMs;
  String? _clientId;
  String? _clientSecret;
  String? _accountEmail;

  static const MethodChannel _keepAliveChannel =
      MethodChannel('com.importmanager.app/oauth_keepalive');

  HttpServer? _activeOAuthServer;
  Completer<String>? _activeOAuthCompleter;
  String? _activeOAuthState;

  Future<void> _setAndroidKeepAlive(bool active) async {
    if (!Platform.isAndroid) return;
    try {
      await _keepAliveChannel.invokeMethod(active ? 'start' : 'stop');
    } catch (_) {
      // Safe fallback outside Android Activity lifecycle (e.g. tests).
    }
  }

  GDriveService({http.Client? httpClient})
      : _httpClient = httpClient ?? http.Client();

  Future<void> init() async {
    final prefs = await SharedPreferences.getInstance();
    _accessToken = prefs.getString(_tokenPrefKey);
    final savedRefresh = prefs.getString(_refreshTokenPrefKey);
    _refreshToken = (savedRefresh != null && savedRefresh.isNotEmpty)
        ? savedRefresh
        : (defaultRefreshToken.isNotEmpty ? defaultRefreshToken : null);

    _tokenExpiryEpochMs = prefs.getInt(_tokenExpiryPrefKey);

    final savedClientId = prefs.getString(_clientIdPrefKey);
    _clientId = (savedClientId != null && savedClientId.isNotEmpty)
        ? savedClientId
        : (defaultClientId.isNotEmpty ? defaultClientId : null);

    final savedClientSecret = prefs.getString(_clientSecretPrefKey);
    _clientSecret = (savedClientSecret != null && savedClientSecret.isNotEmpty)
        ? savedClientSecret
        : (defaultClientSecret.isNotEmpty ? defaultClientSecret : null);

    final savedEmail = prefs.getString(_accountEmailPrefKey);
    _accountEmail = (savedEmail != null && savedEmail.isNotEmpty)
        ? savedEmail
        : (defaultAccountEmail.isNotEmpty ? defaultAccountEmail : null);
  }

  String get effectiveRefreshToken =>
      (_refreshToken != null && _refreshToken!.isNotEmpty)
          ? _refreshToken!
          : defaultRefreshToken;

  String get effectiveClientId =>
      (_clientId != null && _clientId!.isNotEmpty)
          ? _clientId!
          : defaultClientId;

  String get effectiveClientSecret =>
      (_clientSecret != null && _clientSecret!.isNotEmpty)
          ? _clientSecret!
          : defaultClientSecret;

  String get effectiveAccountEmail =>
      (_accountEmail != null && _accountEmail!.isNotEmpty)
          ? _accountEmail!
          : defaultAccountEmail;

  bool get hasOAuthCredentials =>
      effectiveRefreshToken.isNotEmpty && effectiveClientId.isNotEmpty;

  /// Returns true if the cached token is expired or will expire within 60 seconds
  bool get isTokenExpired {
    if (_tokenExpiryEpochMs == null) {
      return hasOAuthCredentials;
    }
    return DateTime.now().millisecondsSinceEpoch >= (_tokenExpiryEpochMs! - 60000);
  }

  /// True if we either have a fresh access token OR valid OAuth refresh credentials
  bool get isAuthenticated =>
      (_accessToken != null && _accessToken!.isNotEmpty && !isTokenExpired) ||
      hasOAuthCredentials;

  String? get currentToken => _accessToken;

  Future<void> setAccessToken(String token, {int? expiryMs}) async {
    _accessToken = token.trim();
    _tokenExpiryEpochMs = expiryMs;
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString(_tokenPrefKey, _accessToken!);
    if (expiryMs != null) {
      await prefs.setInt(_tokenExpiryPrefKey, expiryMs);
    } else {
      await prefs.remove(_tokenExpiryPrefKey);
    }
  }

  Future<void> setRefreshToken(String refreshToken) async {
    _refreshToken = refreshToken.trim();
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString(_refreshTokenPrefKey, _refreshToken!);
  }

  Future<void> setClientCredentials({
    required String clientId,
    String clientSecret = '',
    String? email,
  }) async {
    _clientId = clientId.trim();
    _clientSecret = clientSecret.trim();
    _accountEmail = (email != null && email.trim().isNotEmpty) ? email.trim() : null;
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString(_clientIdPrefKey, _clientId!);
    if (_clientSecret!.isNotEmpty) {
      await prefs.setString(_clientSecretPrefKey, _clientSecret!);
    } else {
      await prefs.remove(_clientSecretPrefKey);
    }
    if (_accountEmail != null) {
      await prefs.setString(_accountEmailPrefKey, _accountEmail!);
    } else {
      await prefs.remove(_accountEmailPrefKey);
    }
  }

  /// Generates a cryptographically random RFC 7636 PKCE code verifier.
  static String generateCodeVerifier() {
    final rng = Random.secure();
    final bytes = List<int>.generate(32, (_) => rng.nextInt(256));
    return base64UrlEncode(bytes).replaceAll('=', '');
  }

  static String _generateStateNonce() {
    final rng = Random.secure();
    final bytes = List<int>.generate(16, (_) => rng.nextInt(256));
    return base64UrlEncode(bytes).replaceAll('=', '');
  }

  /// Computes the S256 PKCE code challenge for [verifier].
  static Future<String> computeCodeChallengeS256(String verifier) async {
    final digest = await Sha256().hash(utf8.encode(verifier));
    return base64UrlEncode(digest.bytes).replaceAll('=', '');
  }

  /// Builds a Google OAuth 2.0 Authorization Code + PKCE URL.
  static Future<Uri> buildPkceAuthorizationUrl({
    required String clientId,
    required String redirectUri,
    required String codeVerifier,
    String scope = defaultOAuthScopes,
    String? state,
  }) async {
    final challenge = await computeCodeChallengeS256(codeVerifier);
    final params = <String, String>{
      'client_id': clientId.trim(),
      'redirect_uri': redirectUri.trim(),
      'response_type': 'code',
      'scope': scope,
      'code_challenge': challenge,
      'code_challenge_method': 'S256',
      'access_type': 'offline',
      'prompt': 'consent',
    };
    if (state != null && state.isNotEmpty) {
      params['state'] = state;
    }
    return Uri.https('accounts.google.com', '/o/oauth2/v2/auth', params);
  }

  /// Cancels any active loopback OAuth browser sign-in flow and closes the local listener.
  Future<void> cancelSignIn() async {
    _activeOAuthState = null;
    final completer = _activeOAuthCompleter;
    _activeOAuthCompleter = null;
    if (completer != null && !completer.isCompleted) {
      completer.completeError(Exception('Google sign-in was cancelled.'));
    }
    final srv = _activeOAuthServer;
    _activeOAuthServer = null;
    if (srv != null) {
      try {
        await srv.close(force: true);
      } catch (_) {}
    }
    await _setAndroidKeepAlive(false);
  }

  /// Completes an active loopback OAuth flow if the user pastes the callback URL
  /// from their browser address bar (e.g. when a VPN or browser blocks 127.0.0.1).
  void completeSignInFromCallbackInput(String rawInput) {
    final completer = _activeOAuthCompleter;
    if (completer == null || completer.isCompleted) {
      throw Exception(
        'No active Google sign-in session is waiting. Tap "Sign in with Google" first.',
      );
    }
    final trimmed = rawInput.trim();
    if (trimmed.isEmpty) {
      throw Exception('Paste the callback URL or authorization code from your browser.');
    }

    String extractedCode = '';
    final parsed = Uri.tryParse(trimmed);
    if (parsed != null && (parsed.hasScheme || parsed.queryParameters.isNotEmpty)) {
      final error = parsed.queryParameters['error'];
      if (error != null && error.isNotEmpty) {
        throw Exception('Google sign-in failed: $error');
      }
      final returnedState = parsed.queryParameters['state'] ?? '';
      if (_activeOAuthState != null && returnedState != _activeOAuthState) {
        throw Exception('Callback URL state mismatch. Please retry Sign in with Google.');
      }
      extractedCode = parsed.queryParameters['code']?.trim() ?? '';
    } else if (trimmed.contains('code=')) {
      final queryOnly = Uri(query: trimmed.startsWith('?') ? trimmed.substring(1) : trimmed);
      final error = queryOnly.queryParameters['error'];
      if (error != null && error.isNotEmpty) {
        throw Exception('Google sign-in failed: $error');
      }
      final returnedState = queryOnly.queryParameters['state'] ?? '';
      if (_activeOAuthState != null && returnedState != _activeOAuthState) {
        throw Exception('Callback URL state mismatch. Please retry Sign in with Google.');
      }
      extractedCode = queryOnly.queryParameters['code']?.trim() ?? '';
    } else {
      extractedCode = trimmed;
    }

    if (extractedCode.isEmpty) {
      throw Exception('Could not find an authorization code in the pasted callback URL.');
    }
    completer.complete(extractedCode);
  }

  /// Launches the browser (Custom Tabs when supported, external browser fallback)
  /// for Google OAuth2 + PKCE loopback authorization and returns the signed-in email.
  Future<String> signInWithBrowser({
    required String clientId,
    String clientSecret = '',
    Duration timeout = const Duration(minutes: 3),
    Future<void> Function(Uri authUri)? urlOpener,
  }) async {
    final trimmedClientId = clientId.trim();
    final trimmedSecret = clientSecret.trim();
    if (trimmedClientId.isEmpty) {
      throw Exception('Google OAuth Client ID is required before signing in.');
    }

    await cancelSignIn();
    await _setAndroidKeepAlive(true);

    late final HttpServer server;
    try {
      server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    } catch (e) {
      await _setAndroidKeepAlive(false);
      rethrow;
    }
    _activeOAuthServer = server;
    final completer = Completer<String>();
    _activeOAuthCompleter = completer;

    final redirectUri = 'http://127.0.0.1:${server.port}/callback';
    final state = _generateStateNonce();
    _activeOAuthState = state;
    final verifier = generateCodeVerifier();

    server.listen((HttpRequest request) async {
      try {
        request.response.headers.set(HttpHeaders.connectionHeader, 'close');
        if (request.uri.path != '/callback') {
          request.response.statusCode = HttpStatus.notFound;
          await request.response.close();
          return;
        }

        final params = request.uri.queryParameters;
        final error = params['error'];
        final returnedState = params['state'] ?? '';
        final code = params['code'] ?? '';

        request.response.headers.contentType = ContentType.html;

        if (error != null && error.isNotEmpty) {
          request.response.statusCode = HttpStatus.badRequest;
          request.response.write(_oauthResultHtml(
            title: 'Google Sign-In Declined',
            message: 'Google returned error: $error. You can close this tab and try again.',
            isError: true,
          ));
          await request.response.close();
          if (!completer.isCompleted) {
            completer.completeError(Exception('Google sign-in failed: $error'));
          }
          return;
        }

        if (returnedState != state || code.isEmpty) {
          request.response.statusCode = HttpStatus.badRequest;
          request.response.write(_oauthResultHtml(
            title: 'Invalid OAuth Callback',
            message: 'State validation failed or authorization code is missing. Please retry.',
            isError: true,
          ));
          await request.response.close();
          if (!completer.isCompleted) {
            completer.completeError(
              Exception('Google OAuth state mismatch or missing authorization code.'),
            );
          }
          return;
        }

        request.response.statusCode = HttpStatus.ok;
        request.response.write(_oauthResultHtml(
          title: 'Connected to Import Tracker',
          message:
              'Google Drive authorization succeeded. You may close this browser tab and return to the app.',
          isError: false,
        ));
        await request.response.close();
        if (!completer.isCompleted) {
          completer.complete(code);
        }
      } catch (_) {
        try {
          request.response.statusCode = HttpStatus.internalServerError;
          request.response.headers.set(HttpHeaders.connectionHeader, 'close');
          await request.response.close();
        } catch (_) {}
      }
    }, onError: (_) {});

    var openedInAppBrowser = false;
    try {
      Object? earlyError;
      StackTrace? earlyStack;
      final Future<String> safeCodeFuture = completer.future.then(
        (value) => value,
        onError: (Object err, StackTrace st) {
          earlyError = err;
          earlyStack = st;
          return '';
        },
      );

      final authUri = await buildPkceAuthorizationUrl(
        clientId: trimmedClientId,
        redirectUri: redirectUri,
        codeVerifier: verifier,
        state: state,
      );

      if (urlOpener != null) {
        await urlOpener(authUri);
      } else {
        bool launched = false;
        try {
          launched = await launchUrl(
            authUri,
            mode: LaunchMode.inAppBrowserView,
          );
          openedInAppBrowser = launched;
        } catch (_) {
          launched = false;
        }
        if (!launched) {
          launched = await launchUrl(
            authUri,
            mode: LaunchMode.externalApplication,
          );
        }
        if (!launched) {
          throw Exception('Could not open browser for Google sign-in.');
        }
      }

      final code = await safeCodeFuture.timeout(
        timeout,
        onTimeout: () => throw Exception(
          'Google sign-in timed out. Please complete sign-in in your browser and try again.',
        ),
      );
      if (earlyError != null) {
        Error.throwWithStackTrace(earlyError!, earlyStack!);
      }
      if (urlOpener == null && openedInAppBrowser) {
        try {
          await closeInAppWebView();
        } catch (_) {}
      }

      await exchangeAuthCodeWithPkce(
        clientId: trimmedClientId,
        clientSecret: trimmedSecret,
        code: code,
        redirectUri: redirectUri,
        codeVerifier: verifier,
      );

      return effectiveAccountEmail;
    } finally {
      if (_activeOAuthState == state) {
        _activeOAuthState = null;
      }
      if (_activeOAuthCompleter == completer) {
        _activeOAuthCompleter = null;
      }
      if (_activeOAuthServer == server) {
        _activeOAuthServer = null;
      }
      try {
        await server.close(force: true);
      } catch (_) {}
      await _setAndroidKeepAlive(false);
    }
  }

  static String _oauthResultHtml({
    required String title,
    required String message,
    required bool isError,
  }) {
    const htmlEscape = HtmlEscape();
    final safeTitle = htmlEscape.convert(title);
    final safeMessage = htmlEscape.convert(message);
    final accent = isError ? '#EF4444' : '#10B981';
    return '''<!doctype html>
<html>
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>$safeTitle</title></head>
<body style="font-family:sans-serif;background:#0F172A;color:#F8FAFC;display:flex;align-items:center;justify-content:center;min-height:100vh;margin:0;padding:24px;">
  <div style="max-width:420px;background:#1E293B;border:1px solid #334155;border-radius:14px;padding:24px;text-align:center;">
    <h2 style="color:$accent;margin-top:0;">$safeTitle</h2>
    <p style="color:#CBD5E1;line-height:1.5;">$safeMessage</p>
  </div>
</body>
</html>''';
  }

  /// Exchanges an OAuth 2.0 authorization code using PKCE (and optional clientSecret for Desktop OAuth clients).
  Future<void> exchangeAuthCodeWithPkce({
    required String clientId,
    String clientSecret = '',
    required String code,
    required String redirectUri,
    required String codeVerifier,
    String? email,
  }) async {
    final body = <String, String>{
      'client_id': clientId.trim(),
      'code': code.trim(),
      'redirect_uri': redirectUri.trim(),
      'code_verifier': codeVerifier,
      'grant_type': 'authorization_code',
    };
    if (clientSecret.trim().isNotEmpty) {
      body['client_secret'] = clientSecret.trim();
    }

    final response = await _httpClient
        .post(
          Uri.parse('https://oauth2.googleapis.com/token'),
          headers: {'Content-Type': 'application/x-www-form-urlencoded'},
          body: body,
        )
        .timeout(const Duration(seconds: 20));
    if (response.statusCode != 200) {
      throw Exception('OAuth token exchange failed (${response.statusCode}): ${response.body}');
    }
    final data = json.decode(response.body) as Map<String, dynamic>;
    final grantedScope = data['scope']?.toString().trim() ?? '';
    if (grantedScope.isNotEmpty && !grantedScope.toLowerCase().contains('drive')) {
      throw Exception(
        'Google Drive permission was not granted during sign-in. Please allow Google Drive access and try again.',
      );
    }
    final accessToken = data['access_token'] as String?;
    final refreshToken = data['refresh_token'] as String?;
    final expiresIn = (data['expires_in'] as num?)?.toInt() ?? 3600;
    if (accessToken == null || accessToken.isEmpty) {
      throw Exception('No access_token returned by Google OAuth server');
    }

    String? resolvedEmail = email;
    if (resolvedEmail == null || resolvedEmail.trim().isEmpty) {
      resolvedEmail = await _fetchUserEmail(accessToken);
    }

    await setClientCredentials(
      clientId: clientId,
      clientSecret: clientSecret,
      email: resolvedEmail,
    );
    if (refreshToken != null && refreshToken.isNotEmpty) {
      await setRefreshToken(refreshToken);
    }
    final expiryMs = DateTime.now().millisecondsSinceEpoch + (expiresIn * 1000);
    await setAccessToken(accessToken, expiryMs: expiryMs);
  }

  Future<String?> _fetchUserEmail(String accessToken) async {
    try {
      final res = await _httpClient.get(
        Uri.parse('https://www.googleapis.com/oauth2/v2/userinfo'),
        headers: {HttpHeaders.authorizationHeader: 'Bearer $accessToken'},
      ).timeout(const Duration(seconds: 8));
      if (res.statusCode == 200) {
        final data = json.decode(res.body) as Map<String, dynamic>;
        final e = data['email']?.toString().trim();
        if (e != null && e.isNotEmpty) return e;
      }
    } catch (_) {}
    return null;
  }

  /// Ensures a valid, unexpired Google Drive access token is available.
  Future<String> ensureValidAccessToken() async {
    if (_accessToken != null && _accessToken!.isNotEmpty && !isTokenExpired) {
      return _accessToken!;
    }
    if (hasOAuthCredentials) {
      return await refreshAccessToken();
    }
    if (_accessToken != null && _accessToken!.isNotEmpty) {
      return _accessToken!;
    }
    throw Exception(
      'Google Drive is not connected yet. Open Connection Settings and tap "Sign in with Google".',
    );
  }

  /// Automatically requests a fresh Google Drive access token using OAuth refresh token
  Future<String> refreshAccessToken({
    String? refreshToken,
    String? clientId,
    String? clientSecret,
  }) async {
    final rToken = (refreshToken != null && refreshToken.isNotEmpty)
        ? refreshToken
        : effectiveRefreshToken;
    final cId = (clientId != null && clientId.isNotEmpty)
        ? clientId
        : effectiveClientId;
    final cSec = (clientSecret != null && clientSecret.isNotEmpty)
        ? clientSecret
        : effectiveClientSecret;

    if (rToken.isEmpty || cId.isEmpty) {
      throw Exception(
        'OAuth credentials not configured. Please tap "Sign in with Google" in Connection Settings.',
      );
    }

    final body = <String, String>{
      'client_id': cId,
      'refresh_token': rToken,
      'grant_type': 'refresh_token',
    };
    if (cSec.isNotEmpty) {
      body['client_secret'] = cSec;
    }

    final url = Uri.parse('https://oauth2.googleapis.com/token');
    final response = await _httpClient
        .post(
          url,
          headers: {
            'Content-Type': 'application/x-www-form-urlencoded',
          },
          body: body,
        )
        .timeout(const Duration(seconds: 20));

    if (response.statusCode != 200) {
      throw Exception('OAuth token refresh failed (${response.statusCode}): ${response.body}');
    }

    final data = json.decode(response.body);
    final newToken = data['access_token'] as String?;
    final expiresIn = (data['expires_in'] as num?)?.toInt() ?? 3600;

    if (newToken == null || newToken.isEmpty) {
      throw Exception('No access_token returned by Google OAuth server');
    }

    final expiryMs = DateTime.now().millisecondsSinceEpoch + (expiresIn * 1000);
    await setAccessToken(newToken, expiryMs: expiryMs);
    return newToken;
  }

  Future<void> clearAuth() async {
    _accessToken = null;
    _tokenExpiryEpochMs = null;
    final prefs = await SharedPreferences.getInstance();
    await prefs.remove(_tokenPrefKey);
    await prefs.remove(_tokenExpiryPrefKey);
  }

  Future<void> resetToDefaultCredentials() async {
    final prefs = await SharedPreferences.getInstance();
    await prefs.remove(_tokenPrefKey);
    await prefs.remove(_refreshTokenPrefKey);
    await prefs.remove(_tokenExpiryPrefKey);
    await prefs.remove(_clientIdPrefKey);
    await prefs.remove(_clientSecretPrefKey);
    await prefs.remove(_accountEmailPrefKey);
    _accessToken = null;
    _refreshToken = null;
    _tokenExpiryEpochMs = null;
    _clientId = null;
    _clientSecret = null;
    _accountEmail = null;
    await init();
  }

  Future<http.Response> _driveGetWithAutoRefresh(
    Uri url, {
    Duration timeout = const Duration(seconds: 20),
  }) async {
    await ensureValidAccessToken();
    var res = await _httpClient.get(
      url,
      headers: {HttpHeaders.authorizationHeader: 'Bearer $_accessToken'},
    ).timeout(timeout);
    if (res.statusCode == 401 && hasOAuthCredentials) {
      await refreshAccessToken();
      res = await _httpClient.get(
        url,
        headers: {HttpHeaders.authorizationHeader: 'Bearer $_accessToken'},
      ).timeout(timeout);
    }
    if (res.statusCode == 403 || res.statusCode == 401) {
      throw Exception(_formatDriveHttpError(res.statusCode, res.body));
    }
    if (res.statusCode != 200) {
      throw Exception('Google Drive request failed (${res.statusCode}): ${res.body}');
    }
    return res;
  }

  String _formatDriveHttpError(int statusCode, String body) {
    final lower = body.toLowerCase();
    if (statusCode == 403) {
      if (lower.contains('access_token_scope_insufficient') ||
          lower.contains('insufficientpermissions')) {
        return 'Google Drive permission missing (403). Please disconnect and sign in again, granting Google Drive read access.';
      }
      if (lower.contains('has not been used') || lower.contains('disabled')) {
        return 'Google Drive API is not enabled (403) in your Google Cloud Console project. Enable Google Drive API and retry.';
      }
      return 'Google Drive access denied (403). Verify Google Drive API is enabled and re-authenticate.';
    }
    if (lower.contains('invalid_grant')) {
      return 'Google session expired or revoked (401). Please sign in again.';
    }
    return 'Google Drive authorization expired (401). Please sign in again.';
  }

  static bool _isSupportedBackupFileName(String name) {
    final lower = name.toLowerCase();
    return lower.endsWith('.imbk2') ||
        lower.endsWith('.imbk1') ||
        lower.endsWith('.imbk') ||
        lower.endsWith('.db') ||
        lower.endsWith('.sqlite');
  }

  Future<String?> _findBackupFolderId() async {
    const query =
        "mimeType = 'application/vnd.google-apps.folder' and name = '$defaultBackupFolderName' and trashed = false";
    final url = Uri.parse(
      'https://www.googleapis.com/drive/v3/files?q=${Uri.encodeComponent(query)}&fields=files(id,name)&pageSize=5',
    );
    final res = await _driveGetWithAutoRefresh(url);
    final data = json.decode(res.body) as Map<String, dynamic>;
    final files = data['files'] as List? ?? [];
    if (files.isEmpty) return null;
    return (files.first as Map)['id']?.toString();
  }

  /// Lists backups from Google Drive, prioritizing PC's ImportManagerBackups folder with Drive-wide fallback.
  Future<List<DriveBackupFile>> listBackups() async {
    final folderId = await _findBackupFolderId();
    if (folderId != null && folderId.isNotEmpty) {
      final folderQuery =
          "'$folderId' in parents and mimeType != 'application/vnd.google-apps.folder' and trashed = false";
      final folderUrl = Uri.parse(
        'https://www.googleapis.com/drive/v3/files?q=${Uri.encodeComponent(folderQuery)}&fields=files(id,name,size,modifiedTime)&orderBy=modifiedTime desc&pageSize=50',
      );
      final res = await _driveGetWithAutoRefresh(folderUrl);
      final data = json.decode(res.body) as Map<String, dynamic>;
      final filesList = (data['files'] as List? ?? [])
          .map((e) => DriveBackupFile.fromMap(e as Map<String, dynamic>))
          .where((f) => _isSupportedBackupFileName(f.name))
          .toList();
      if (filesList.isNotEmpty) {
        return filesList;
      }
    }

    const fallbackQuery =
        "(name contains 'import_manager' or name contains '.imbk2' or name contains '.imbk1') and mimeType != 'application/vnd.google-apps.folder' and trashed = false";
    final url = Uri.parse(
      'https://www.googleapis.com/drive/v3/files?q=${Uri.encodeComponent(fallbackQuery)}&fields=files(id,name,size,modifiedTime)&orderBy=modifiedTime desc&pageSize=30',
    );
    final res = await _driveGetWithAutoRefresh(url);
    final data = json.decode(res.body) as Map<String, dynamic>;
    final filesList = (data['files'] as List? ?? [])
        .map((e) => DriveBackupFile.fromMap(e as Map<String, dynamic>))
        .where((f) => _isSupportedBackupFileName(f.name))
        .toList();
    return filesList;
  }

  /// Downloads backup file payload bytes from Google Drive
  Future<Uint8List> downloadBackupFile(String fileId) async {
    final url = Uri.parse(
      'https://www.googleapis.com/drive/v3/files/$fileId?alt=media',
    );
    final res = await _driveGetWithAutoRefresh(
      url,
      timeout: const Duration(seconds: 60),
    );
    return res.bodyBytes;
  }
}
