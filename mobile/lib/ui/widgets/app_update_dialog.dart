import 'package:flutter/material.dart';
import '../../constants/app_colors.dart';
import '../../services/app_update_service.dart';

class AppUpdateDialog extends StatefulWidget {
  final AppUpdateService? updateService;

  const AppUpdateDialog({super.key, this.updateService});

  static Future<void> show(BuildContext context, {AppUpdateService? updateService}) {
    return showDialog<void>(
      context: context,
      builder: (_) => AppUpdateDialog(updateService: updateService),
    );
  }

  @override
  State<AppUpdateDialog> createState() => _AppUpdateDialogState();
}

class _AppUpdateDialogState extends State<AppUpdateDialog> {
  bool _checking = false;
  bool _downloading = false;
  double _downloadProgress = 0.0;
  String? _downloadedPath;
  String? _actionError;
  AppUpdateCheckResult? _result;
  String _currentVersion = '...';

  AppUpdateService get _service => widget.updateService ?? AppUpdateService.instance;

  @override
  void initState() {
    super.initState();
    _initAndCheck();
  }

  Future<void> _initAndCheck() async {
    final ver = await _service.getCurrentVersion();
    if (mounted) {
      setState(() => _currentVersion = ver);
    }
    await _handleCheck();
  }

  Future<void> _handleCheck() async {
    setState(() {
      _checking = true;
      _downloadedPath = null;
      _actionError = null;
    });
    final res = await _service.checkForUpdate();
    if (mounted) {
      setState(() {
        _result = res;
        _currentVersion = res.currentVersion;
        _checking = false;
      });
    }
  }

  Future<void> _handleDownloadAndInstall() async {
    final result = _result;
    if (result == null) return;
    if (result.downloadUrl.isEmpty) {
      await _service.openReleasePage(result.releaseUrl);
      return;
    }

    if (_downloadedPath != null) {
      setState(() => _actionError = null);
      try {
        await _service.installApk(
          _downloadedPath!,
          fallbackReleaseUrl: result.releaseUrl,
        );
        if (mounted) Navigator.pop(context);
      } catch (e) {
        if (mounted) {
          setState(() {
            _actionError = e.toString().replaceAll('Exception: ', '');
          });
        }
      }
      return;
    }

    setState(() {
      _downloading = true;
      _downloadProgress = 0.0;
      _actionError = null;
    });

    try {
      final path = await _service.downloadUpdate(
        result,
        onProgress: (p) {
          if (mounted) setState(() => _downloadProgress = p);
        },
      );
      if (mounted) {
        setState(() {
          _downloadedPath = path;
          _downloading = false;
        });
      }
      await _service.installApk(
        path,
        fallbackReleaseUrl: result.releaseUrl,
      );
      if (mounted) Navigator.pop(context);
    } catch (e) {
      if (mounted) {
        setState(() {
          _downloading = false;
          _actionError = e.toString().replaceAll('Exception: ', '');
        });
      }
    }
  }

  String _formatSize(int bytes) {
    if (bytes <= 0) return '';
    return '${(bytes / (1024 * 1024)).toStringAsFixed(1)} MB';
  }

  @override
  Widget build(BuildContext context) {
    final res = _result;
    final hasDownloadableApk = res?.downloadUrl.isNotEmpty == true;

    return AlertDialog(
      backgroundColor: AppColors.darkCard,
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(16)),
      title: const Row(
        children: [
          Icon(Icons.system_update_alt, color: AppColors.primaryLight, size: 22),
          SizedBox(width: 10),
          Text('Software Updates', style: TextStyle(fontSize: 17, fontWeight: FontWeight.bold)),
        ],
      ),
      content: SizedBox(
        width: double.maxFinite,
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Container(
                padding: const EdgeInsets.all(12),
                decoration: BoxDecoration(
                  color: AppColors.darkSurface,
                  borderRadius: BorderRadius.circular(10),
                  border: Border.all(color: AppColors.darkBorder),
                ),
                child: Row(
                  mainAxisAlignment: MainAxisAlignment.spaceBetween,
                  children: [
                    Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        const Text('Installed Version',
                            style: TextStyle(fontSize: 11, color: AppColors.darkMutedText)),
                        const SizedBox(height: 2),
                        Text('v$_currentVersion',
                            style: const TextStyle(fontWeight: FontWeight.bold, fontSize: 14)),
                      ],
                    ),
                    Column(
                      crossAxisAlignment: CrossAxisAlignment.end,
                      children: [
                        const Text('Latest on GitHub',
                            style: TextStyle(fontSize: 11, color: AppColors.darkMutedText)),
                        const SizedBox(height: 2),
                        Text(
                          res?.latestVersion.isNotEmpty == true
                              ? 'v${res!.latestVersion}'
                              : 'Checking...',
                          style: const TextStyle(fontWeight: FontWeight.bold, fontSize: 14),
                        ),
                      ],
                    ),
                  ],
                ),
              ),
              const SizedBox(height: 14),
              if (_checking)
                const Padding(
                  padding: EdgeInsets.symmetric(vertical: 20),
                  child: Column(
                    children: [
                      CircularProgressIndicator(strokeWidth: 2.5),
                      SizedBox(height: 10),
                      Text('Checking GitHub Releases...',
                          style: TextStyle(fontSize: 12.5, color: AppColors.darkMutedText)),
                    ],
                  ),
                )
              else if (res?.updateAvailable == true) ...[
                Container(
                  padding: const EdgeInsets.all(12),
                  decoration: BoxDecoration(
                    color: AppColors.primary.withAlpha(28),
                    borderRadius: BorderRadius.circular(10),
                    border: Border.all(color: AppColors.primaryLight.withAlpha(90)),
                  ),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        'New version v${res!.latestVersion} available!',
                        style: const TextStyle(fontWeight: FontWeight.bold, fontSize: 13.5),
                      ),
                      const SizedBox(height: 4),
                      Text(
                        hasDownloadableApk
                            ? '${res.assetName}${res.assetSize > 0 ? ' • ${_formatSize(res.assetSize)}' : ''}'
                            : 'No Android APK attached to this release yet. Open GitHub Release to check assets.',
                        style: const TextStyle(fontSize: 11.5, color: AppColors.darkMutedText),
                      ),
                    ],
                  ),
                ),
                if (res.releaseNotes.isNotEmpty) ...[
                  const SizedBox(height: 12),
                  const Text("What's New:",
                      style: TextStyle(fontSize: 12, color: AppColors.darkMutedText)),
                  const SizedBox(height: 6),
                  Container(
                    constraints: const BoxConstraints(maxHeight: 160),
                    padding: const EdgeInsets.all(10),
                    decoration: BoxDecoration(
                      color: AppColors.darkSurface,
                      borderRadius: BorderRadius.circular(8),
                      border: Border.all(color: AppColors.darkBorder),
                    ),
                    child: SingleChildScrollView(
                      child: Text(
                        res.releaseNotes,
                        style: const TextStyle(fontSize: 12, height: 1.35),
                      ),
                    ),
                  ),
                ],
                if (_downloading) ...[
                  const SizedBox(height: 12),
                  LinearProgressIndicator(value: _downloadProgress > 0 ? _downloadProgress : null),
                  const SizedBox(height: 6),
                  Text(
                    'Downloading & verifying SHA-256 (${(_downloadProgress * 100).toStringAsFixed(0)}%)...',
                    style: const TextStyle(fontSize: 11.5, color: AppColors.darkMutedText),
                  ),
                ] else if (_downloadedPath != null) ...[
                  const SizedBox(height: 12),
                  Container(
                    padding: const EdgeInsets.all(10),
                    decoration: BoxDecoration(
                      color: AppColors.delivered.withAlpha(25),
                      borderRadius: BorderRadius.circular(8),
                      border: Border.all(color: AppColors.delivered.withAlpha(90)),
                    ),
                    child: const Text(
                      'APK verified (SHA-256). Ready to install.',
                      style: TextStyle(fontSize: 12, color: AppColors.deliveredLight),
                    ),
                  ),
                ],
              ] else if (res?.error != null)
                Container(
                  padding: const EdgeInsets.all(12),
                  decoration: BoxDecoration(
                    color: AppColors.customsClearance.withAlpha(25),
                    borderRadius: BorderRadius.circular(10),
                    border: Border.all(color: AppColors.customsClearance.withAlpha(80)),
                  ),
                  child: Text(
                    res!.error!,
                    style: const TextStyle(fontSize: 12, color: AppColors.customsClearanceLight),
                  ),
                )
              else if (res != null)
                const Padding(
                  padding: EdgeInsets.symmetric(vertical: 14),
                  child: Column(
                    children: [
                      Icon(Icons.check_circle_outline, color: AppColors.deliveredLight, size: 36),
                      SizedBox(height: 8),
                      Text('You are on the latest version',
                          style: TextStyle(fontWeight: FontWeight.bold, fontSize: 14)),
                      SizedBox(height: 4),
                      Text(
                        'Import Tracker is up to date with GitHub Releases.',
                        textAlign: TextAlign.center,
                        style: TextStyle(fontSize: 12, color: AppColors.darkMutedText),
                      ),
                    ],
                  ),
                ),
              if (_actionError != null) ...[
                const SizedBox(height: 12),
                Container(
                  padding: const EdgeInsets.all(10),
                  decoration: BoxDecoration(
                    color: AppColors.delayed.withAlpha(28),
                    borderRadius: BorderRadius.circular(8),
                    border: Border.all(color: AppColors.delayed.withAlpha(110)),
                  ),
                  child: Text(
                    _actionError!,
                    style: const TextStyle(fontSize: 12, color: AppColors.delayedLight),
                  ),
                ),
              ],
            ],
          ),
        ),
      ),
      actions: [
        TextButton(
          onPressed: () => _service.openReleasePage(res?.releaseUrl ?? ''),
          child: const Text('GitHub'),
        ),
        TextButton(
          onPressed: (_checking || _downloading) ? null : _handleCheck,
          child: const Text('Check Again'),
        ),
        TextButton(
          onPressed: () => Navigator.pop(context),
          child: const Text('Close'),
        ),
        if (res?.updateAvailable == true)
          FilledButton(
            onPressed: _downloading ? null : _handleDownloadAndInstall,
            child: Text(
              _downloading
                  ? 'Downloading...'
                  : !hasDownloadableApk
                      ? 'Open Release'
                      : (_downloadedPath != null ? 'Install Now' : 'Update'),
            ),
          ),
      ],
    );
  }
}
