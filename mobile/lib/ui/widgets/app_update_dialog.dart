import 'package:flutter/material.dart';
import '../../constants/app_colors.dart';
import '../../services/app_update_service.dart';

class AppUpdateDialog extends StatefulWidget {
  const AppUpdateDialog({super.key});

  static Future<void> show(BuildContext context) {
    return showDialog<void>(
      context: context,
      builder: (_) => const AppUpdateDialog(),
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
  AppUpdateCheckResult? _result;
  String _currentVersion = '...';

  @override
  void initState() {
    super.initState();
    _initAndCheck();
  }

  Future<void> _initAndCheck() async {
    final ver = await AppUpdateService.instance.getCurrentVersion();
    if (mounted) {
      setState(() => _currentVersion = ver);
    }
    await _handleCheck();
  }

  Future<void> _handleCheck() async {
    setState(() {
      _checking = true;
      _downloadedPath = null;
    });
    final res = await AppUpdateService.instance.checkForUpdate();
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
    if (result == null || result.downloadUrl.isEmpty) return;

    if (_downloadedPath != null) {
      try {
        await AppUpdateService.instance.installApk(
          _downloadedPath!,
          fallbackReleaseUrl: result.releaseUrl,
        );
        if (mounted) Navigator.pop(context);
      } catch (e) {
        if (mounted) {
          ScaffoldMessenger.of(context).showSnackBar(
            SnackBar(
              content: Text(e.toString().replaceAll('Exception: ', '')),
              backgroundColor: AppColors.delayed,
              duration: const Duration(seconds: 6),
            ),
          );
        }
      }
      return;
    }

    setState(() {
      _downloading = true;
      _downloadProgress = 0.0;
    });

    try {
      final path = await AppUpdateService.instance.downloadUpdate(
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
      await AppUpdateService.instance.installApk(
        path,
        fallbackReleaseUrl: result.releaseUrl,
      );
      if (mounted) Navigator.pop(context);
    } catch (e) {
      if (mounted) {
        setState(() => _downloading = false);
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(
            content: Text(e.toString().replaceAll('Exception: ', '')),
            backgroundColor: AppColors.delayed,
            duration: const Duration(seconds: 6),
          ),
        );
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
                        '${res.assetName}${res.assetSize > 0 ? ' • ${_formatSize(res.assetSize)}' : ''}',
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
            ],
          ),
        ),
      ),
      actions: [
        TextButton(
          onPressed: () => AppUpdateService.instance.openReleasePage(res?.releaseUrl ?? ''),
          child: const Text('GitHub'),
        ),
        TextButton(
          onPressed: (_checking || _downloading) ? null : _handleCheck,
          child: const Text('Check Again'),
        ),
        if (res?.updateAvailable == true)
          FilledButton(
            onPressed: _downloading ? null : _handleDownloadAndInstall,
            child: Text(
              _downloading
                  ? 'Downloading...'
                  : (_downloadedPath != null ? 'Install Now' : 'Update'),
            ),
          )
        else
          TextButton(
            onPressed: () => Navigator.pop(context),
            child: const Text('Close'),
          ),
      ],
    );
  }
}
