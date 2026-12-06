import 'package:flutter/material.dart';
import '../../constants/app_colors.dart';
import '../../models/sync_status.dart';
import '../../services/app_update_service.dart';
import '../../services/company_service.dart';
import '../../services/sync_service.dart';
import '../widgets/app_update_dialog.dart';
import '../widgets/company_switcher_badge.dart';

class SyncBackupScreen extends StatefulWidget {
  const SyncBackupScreen({super.key});

  @override
  State<SyncBackupScreen> createState() => _SyncBackupScreenState();
}

class _SyncBackupScreenState extends State<SyncBackupScreen> {
  SyncStatus _status = SyncStatus();
  bool _loading = true;
  bool _syncing = false;
  String _syncStageMessage = '';
  String _appVersion = '2.10.15';

  final TextEditingController _passphraseCtrl = TextEditingController();
  bool _obscurePassphrase = true;

  @override
  void initState() {
    super.initState();
    CompanyService.instance.addListener(_onCompanyChanged);
    _loadState();
  }

  @override
  void dispose() {
    CompanyService.instance.removeListener(_onCompanyChanged);
    _passphraseCtrl.dispose();
    super.dispose();
  }

  void _onCompanyChanged() {
    if (mounted) {
      _loadState();
    }
  }

  Future<void> _loadState() async {
    setState(() => _loading = true);
    try {
      await SyncService.instance.init();
      final status = await SyncService.instance.getStatus();
      final savedPass = await SyncService.instance.getSavedPassphrase();
      final appVer = await AppUpdateService.instance.getCurrentVersion();
      if (savedPass != null && savedPass.isNotEmpty) {
        _passphraseCtrl.text = savedPass;
      } else if (_passphraseCtrl.text.isEmpty) {
        _passphraseCtrl.text = 'Jana@1438';
      }
      if (mounted) {
        setState(() {
          _status = status;
          _appVersion = appVer;
        });
      }
    } catch (e, st) {
      debugPrint('Error loading sync state: $e\n$st');
    } finally {
      if (mounted) setState(() => _loading = false);
    }
  }

  Future<void> _handleRestoreFromFile() async {
    setState(() {
      _syncing = true;
      _syncStageMessage = 'Decrypting & validating backup...';
    });
    try {
      final updatedStatus = await SyncService.instance.restoreFromFilePicker(
        passphrase: _passphraseCtrl.text.trim(),
      );
      if (mounted) {
        setState(() => _status = updatedStatus);
        ScaffoldMessenger.of(context).showSnackBar(
          const SnackBar(
            content: Text('✓ Backup successfully restored and database updated!'),
            backgroundColor: AppColors.delivered,
          ),
        );
      }
    } catch (e) {
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(
            content: Text('Restore error: ${e.toString().replaceAll('Exception: ', '')}'),
            backgroundColor: AppColors.delayed,
          ),
        );
      }
    } finally {
      if (mounted) {
        setState(() {
          _syncing = false;
          _syncStageMessage = '';
        });
      }
    }
  }

  Future<void> _handleDirectSync({
    String? serverUrl,
    String? email,
    String? password,
  }) async {
    setState(() {
      _syncing = true;
      _syncStageMessage = 'Downloading & restoring live backup from PC...';
    });
    try {
      final updatedStatus = await SyncService.instance.syncFromMobileServer(
        serverUrl: serverUrl,
        email: email,
        password: password,
        passphrase: _passphraseCtrl.text.trim(),
      );
      if (mounted) {
        setState(() => _status = updatedStatus);
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(
            content: Text(
              '✓ Live data synced via Email & Password (${updatedStatus.lastBackupFileName})!',
            ),
            backgroundColor: AppColors.delivered,
          ),
        );
      }
    } catch (e) {
      if (mounted) {
        final errorMsg = e.toString().replaceAll('Exception: ', '');
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(
            content: Text('Direct Sync error: $errorMsg'),
            backgroundColor: AppColors.delayed,
            duration: const Duration(seconds: 6),
            action: SnackBarAction(
              label: 'Settings',
              textColor: Colors.white,
              onPressed: () => _showConnectionSettingsDialog(initialTabIndex: 0),
            ),
          ),
        );
      }
    } finally {
      if (mounted) {
        setState(() {
          _syncing = false;
          _syncStageMessage = '';
        });
      }
    }
  }

  Future<void> _handleSyncFromDrive() async {
    if (!SyncService.instance.gdrive.isAuthenticated) {
      _showConnectionSettingsDialog(initialTabIndex: 1);
      return;
    }

    await _showDriveBackupsPicker();
  }

  Future<void> _restoreSelectedDriveBackup(DriveBackupFile file) async {
    setState(() {
      _syncing = true;
      _syncStageMessage = 'Downloading ${file.name} from Google Drive...';
    });
    try {
      final bytes = await SyncService.instance.gdrive.downloadBackupFile(file.id);
      if (mounted) {
        setState(() => _syncStageMessage = 'Decrypting & validating database...');
      }
      await SyncService.instance.setActiveSyncMode('gdrive');
      final updatedStatus = await SyncService.instance.restoreFromBytes(
        bytes,
        file.name,
        passphrase: _passphraseCtrl.text.trim(),
      );
      if (mounted) {
        setState(() => _status = updatedStatus);
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(
            content: Text('✓ Restored ${file.name} from Google Drive!'),
            backgroundColor: AppColors.delivered,
          ),
        );
      }
    } catch (e) {
      if (mounted) {
        final errorMsg = e.toString().replaceAll('Exception: ', '');
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(
            content: Text('Drive restore error: $errorMsg'),
            backgroundColor: AppColors.delayed,
            duration: const Duration(seconds: 7),
            action: SnackBarAction(
              label: 'Settings',
              textColor: Colors.white,
              onPressed: () => _showConnectionSettingsDialog(initialTabIndex: 1),
            ),
          ),
        );
      }
    } finally {
      if (mounted) {
        setState(() {
          _syncing = false;
          _syncStageMessage = '';
        });
      }
    }
  }

  Future<void> _showDriveBackupsPicker() async {
    setState(() {
      _syncing = true;
      _syncStageMessage = 'Listing ImportManagerBackups on Google Drive...';
    });
    List<DriveBackupFile> files = [];
    String? loadErr;
    try {
      files = await SyncService.instance.gdrive.listBackups();
    } catch (e) {
      loadErr = e.toString().replaceAll('Exception: ', '');
    } finally {
      if (mounted) {
        setState(() {
          _syncing = false;
          _syncStageMessage = '';
        });
      }
    }

    if (!mounted) return;
    if (loadErr != null) {
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text('Drive error: $loadErr'),
          backgroundColor: AppColors.delayed,
          duration: const Duration(seconds: 7),
          action: SnackBarAction(
            label: 'Settings',
            textColor: Colors.white,
            onPressed: () => _showConnectionSettingsDialog(initialTabIndex: 1),
          ),
        ),
      );
      return;
    }

    if (files.isEmpty) {
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(
          content: Text('No .imbk2 or .db backup files found in ImportManagerBackups.'),
          backgroundColor: AppColors.customsClearance,
        ),
      );
      return;
    }

    await showModalBottomSheet<void>(
      context: context,
      backgroundColor: AppColors.darkCard,
      shape: const RoundedRectangleBorder(
        borderRadius: BorderRadius.vertical(top: Radius.circular(18)),
      ),
      builder: (ctx) {
        return SafeArea(
          child: Padding(
            padding: const EdgeInsets.fromLTRB(16, 14, 16, 16),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Row(
                  mainAxisAlignment: MainAxisAlignment.spaceBetween,
                  children: [
                    const Text(
                      'Google Drive Backups',
                      style: TextStyle(fontSize: 16, fontWeight: FontWeight.bold),
                    ),
                    FilledButton.icon(
                      icon: const Icon(Icons.flash_on, size: 16),
                      label: const Text('Sync Latest'),
                      onPressed: () {
                        Navigator.pop(ctx);
                        _restoreSelectedDriveBackup(files.first);
                      },
                    ),
                  ],
                ),
                const SizedBox(height: 10),
                Flexible(
                  child: ListView.separated(
                    shrinkWrap: true,
                    itemCount: files.length,
                    separatorBuilder: (_, _) => const Divider(height: 1),
                    itemBuilder: (_, index) {
                      final f = files[index];
                      final mb = (f.sizeBytes / (1024 * 1024)).toStringAsFixed(2);
                      return ListTile(
                        contentPadding: EdgeInsets.zero,
                        leading: const Icon(Icons.cloud_download_outlined, color: AppColors.accent),
                        title: Text(
                          f.name,
                          style: const TextStyle(fontSize: 13, fontWeight: FontWeight.w600),
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                        ),
                        subtitle: Text(
                          '$mb MB • ${f.modifiedTime}',
                          style: const TextStyle(fontSize: 11.5, color: Color(0xFF94A3B8)),
                        ),
                        trailing: const Icon(Icons.chevron_right),
                        onTap: () {
                          Navigator.pop(ctx);
                          _restoreSelectedDriveBackup(f);
                        },
                      );
                    },
                  ),
                ),
              ],
            ),
          ),
        );
      },
    );
  }

  void _showConnectionSettingsDialog({int initialTabIndex = 0}) {
    showDialog<void>(
      context: context,
      builder: (ctx) => _ConnectionSettingsDialog(
        initialTabIndex: initialTabIndex,
        initialPassphrase: _passphraseCtrl.text,
        onDirectSync: (serverUrl, email, password) => _handleDirectSync(
          serverUrl: serverUrl,
          email: email,
          password: password,
        ),
        onRefreshState: _loadState,
        onShowMessage: (msg, color) {
          if (!mounted) return;
          ScaffoldMessenger.of(context).showSnackBar(
            SnackBar(content: Text(msg), backgroundColor: color),
          );
        },
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final bool isDirect = _status.syncMode == 'direct';
    final bool isConnected = _status.isConnected;

    return Scaffold(
      appBar: AppBar(
        title: const Text('Sync & Backup'),
        actions: [
          const CompanySwitcherBadge(),
          IconButton(
            icon: const Icon(Icons.settings_outlined),
            tooltip: 'Connection Settings',
            onPressed: () => _showConnectionSettingsDialog(),
          ),
        ],
      ),
      body: SingleChildScrollView(
              padding: const EdgeInsets.all(16),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  if (_loading)
                    const Padding(
                      padding: EdgeInsets.only(bottom: 12),
                      child: LinearProgressIndicator(minHeight: 2),
                    ),
                  // Active Company Target Banner
                  AnimatedBuilder(
                    animation: CompanyService.instance,
                    builder: (context, _) {
                      final comp = CompanyService.instance.activeCompany;
                      return Container(
                        margin: const EdgeInsets.only(bottom: 12),
                        padding: const EdgeInsets.all(12),
                        decoration: BoxDecoration(
                          color: AppColors.primary.withAlpha(25),
                          borderRadius: BorderRadius.circular(12),
                          border: Border.all(color: AppColors.primary.withAlpha(70)),
                        ),
                        child: Row(
                          children: [
                            Container(
                              padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
                              decoration: BoxDecoration(
                                color: AppColors.primary,
                                borderRadius: BorderRadius.circular(6),
                              ),
                              child: Text(
                                comp.shortCode,
                                style: const TextStyle(
                                  fontWeight: FontWeight.bold,
                                  fontSize: 11,
                                  color: Colors.white,
                                ),
                              ),
                            ),
                            const SizedBox(width: 10),
                            Expanded(
                              child: Column(
                                crossAxisAlignment: CrossAxisAlignment.start,
                                children: [
                                  Text(
                                    comp.name,
                                    style: const TextStyle(
                                      fontWeight: FontWeight.bold,
                                      fontSize: 13,
                                      color: Colors.white,
                                    ),
                                    maxLines: 1,
                                    overflow: TextOverflow.ellipsis,
                                  ),
                                  Text(
                                    'Active Database: ${comp.dbFileName}',
                                    style: const TextStyle(fontSize: 11, color: Color(0xFF94A3B8)),
                                  ),
                                ],
                              ),
                            ),
                          ],
                        ),
                      );
                    },
                  ),

                  // Sync Status Card
                  Container(
                    padding: const EdgeInsets.all(16),
                    decoration: BoxDecoration(
                      color: Theme.of(context).cardColor,
                      borderRadius: BorderRadius.circular(16),
                      border: Border.all(color: AppColors.darkBorder),
                    ),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Row(
                          mainAxisAlignment: MainAxisAlignment.spaceBetween,
                          children: [
                            Row(
                              children: [
                                Container(
                                  padding: const EdgeInsets.all(8),
                                  decoration: BoxDecoration(
                                    color: AppColors.primary.withAlpha(35),
                                    borderRadius: BorderRadius.circular(10),
                                  ),
                                  child: Icon(
                                    isDirect ? Icons.lan_outlined : Icons.cloud_sync_outlined,
                                    color: AppColors.primaryLight,
                                    size: 22,
                                  ),
                                ),
                                const SizedBox(width: 10),
                                const Text(
                                  'Live Data Sync Status',
                                  style: TextStyle(fontSize: 15, fontWeight: FontWeight.bold),
                                ),
                              ],
                            ),
                            Container(
                              padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
                              decoration: BoxDecoration(
                                color: isConnected
                                    ? AppColors.delivered.withAlpha(30)
                                    : Colors.orange.withAlpha(30),
                                borderRadius: BorderRadius.circular(6),
                              ),
                              child: Text(
                                isConnected
                                    ? (isDirect ? 'CONNECTED (LAN)' : 'CONNECTED (DRIVE)')
                                    : 'STANDALONE',
                                style: TextStyle(
                                  fontSize: 10.5,
                                  fontWeight: FontWeight.bold,
                                  color: isConnected ? AppColors.delivered : Colors.orangeAccent,
                                ),
                              ),
                            ),
                          ],
                        ),
                        const SizedBox(height: 14),
                        const Divider(height: 1, color: Color(0xFF334155)),
                        const SizedBox(height: 12),

                        _buildInfoRow(
                          'Account',
                          _status.accountEmail.isNotEmpty ? _status.accountEmail : 'Not configured',
                        ),
                        _buildInfoRow(
                          'Sync Mode',
                          isDirect
                              ? 'Email & Password (Direct LAN Sync)'
                              : (_status.isConnectedToDrive
                                  ? 'Google Drive Cloud Sync'
                                  : 'Standalone / File Pick'),
                        ),
                        if (isDirect && _status.serverUrl.isNotEmpty)
                          _buildInfoRow('Server Address', _status.serverUrl),
                        _buildInfoRow('Last Updated From Desktop', _status.lastSyncTime),
                        _buildInfoRow('Last Backup File', _status.lastBackupFileName),

                        const SizedBox(height: 14),
                        Row(
                          children: [
                            _buildStatChip('Shipments', '${_status.shipmentCount}'),
                            const SizedBox(width: 6),
                            _buildStatChip('Invoices', '${_status.invoiceCount}'),
                            const SizedBox(width: 6),
                            _buildStatChip('Parts', '${_status.itemCount}'),
                          ],
                        ),
                      ],
                    ),
                  ),

                  if (_syncing && _syncStageMessage.isNotEmpty) ...[
                    const SizedBox(height: 12),
                    Container(
                      padding: const EdgeInsets.all(12),
                      decoration: BoxDecoration(
                        color: AppColors.primary.withAlpha(25),
                        borderRadius: BorderRadius.circular(10),
                        border: Border.all(color: AppColors.primaryLight.withAlpha(70)),
                      ),
                      child: Row(
                        children: [
                          const SizedBox(
                            width: 18,
                            height: 18,
                            child: CircularProgressIndicator(strokeWidth: 2),
                          ),
                          const SizedBox(width: 10),
                          Expanded(
                            child: Text(
                              _syncStageMessage,
                              style: const TextStyle(fontSize: 12.5, fontWeight: FontWeight.w500),
                            ),
                          ),
                        ],
                      ),
                    ),
                  ],

                  const SizedBox(height: 20),
                  const Text(
                    'Backup Passphrase (.imbk2 Decryption)',
                    style: TextStyle(fontSize: 14, fontWeight: FontWeight.bold),
                  ),
                  const SizedBox(height: 6),
                  const Text(
                    'Desktop backups are encrypted with AES-256-GCM. Enter your desktop backup passphrase to decrypt and validate automatically.',
                    style: TextStyle(fontSize: 12, color: Color(0xFF94A3B8)),
                  ),
                  const SizedBox(height: 8),

                  TextField(
                    controller: _passphraseCtrl,
                    obscureText: _obscurePassphrase,
                    decoration: InputDecoration(
                      hintText: 'Enter backup passphrase...',
                      prefixIcon: const Icon(Icons.lock_outline, size: 20),
                      suffixIcon: IconButton(
                        icon: Icon(
                          _obscurePassphrase
                              ? Icons.visibility_outlined
                              : Icons.visibility_off_outlined,
                          size: 20,
                        ),
                        onPressed: () =>
                            setState(() => _obscurePassphrase = !_obscurePassphrase),
                      ),
                    ),
                    onChanged: (val) => SyncService.instance.savePassphrase(val.trim()),
                  ),

                  const SizedBox(height: 24),
                  const Text(
                    'Restore & Sync Actions',
                    style: TextStyle(fontSize: 14, fontWeight: FontWeight.bold),
                  ),
                  const SizedBox(height: 12),

                  // Option 1: Primary Action (Email & Password Connect / Sync)
                  SizedBox(
                    width: double.infinity,
                    height: 52,
                    child: ElevatedButton.icon(
                      onPressed: _syncing
                          ? null
                          : () {
                              if (isDirect && SyncService.instance.mobileSync.isAuthenticated) {
                                _handleDirectSync();
                              } else {
                                _showConnectionSettingsDialog(initialTabIndex: 0);
                              }
                            },
                      icon: _syncing
                          ? const SizedBox(
                              width: 20,
                              height: 20,
                              child: CircularProgressIndicator(strokeWidth: 2, color: Colors.white),
                            )
                          : const Icon(Icons.password_outlined, size: 20),
                      label: Text(
                        _syncing
                            ? 'Processing...'
                            : (isDirect && SyncService.instance.mobileSync.isAuthenticated
                                ? 'Sync Live via Email & Password'
                                : 'Connect via Email & Password (Recommended)'),
                        style: const TextStyle(fontWeight: FontWeight.bold, fontSize: 13.5),
                      ),
                      style: ElevatedButton.styleFrom(
                        backgroundColor: AppColors.primary,
                        foregroundColor: Colors.white,
                        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
                      ),
                    ),
                  ),
                  const SizedBox(height: 10),

                  // Option 2: Google Drive Cloud Sync / Backup Picker
                  SizedBox(
                    width: double.infinity,
                    height: 50,
                    child: OutlinedButton.icon(
                      onPressed: _syncing ? null : _handleSyncFromDrive,
                      icon: const Icon(Icons.add_to_drive, size: 20, color: AppColors.accent),
                      label: Text(
                        _status.isConnectedToDrive
                            ? 'Restore from Google Drive'
                            : 'Connect Google Drive',
                        style: const TextStyle(fontWeight: FontWeight.bold),
                      ),
                      style: OutlinedButton.styleFrom(
                        side: const BorderSide(color: AppColors.primaryLight, width: 1.2),
                        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
                      ),
                    ),
                  ),
                  const SizedBox(height: 10),

                  // Option 3: Pick Backup File
                  SizedBox(
                    width: double.infinity,
                    height: 48,
                    child: OutlinedButton.icon(
                      onPressed: _syncing ? null : _handleRestoreFromFile,
                      icon: const Icon(Icons.file_open_outlined, size: 20, color: Color(0xFF94A3B8)),
                      label: const Text(
                        'Pick Backup File (.imbk2 or .db)',
                        style: TextStyle(color: Color(0xFFCBD5E1)),
                      ),
                      style: OutlinedButton.styleFrom(
                        side: const BorderSide(color: AppColors.darkBorder),
                        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
                      ),
                    ),
                  ),

                  const SizedBox(height: 24),

                  // App Updates Card (PC Parity)
                  ValueListenableBuilder<AppUpdateCheckResult?>(
                    valueListenable: AppUpdateService.instance.latestCheck,
                    builder: (context, updateRes, _) {
                      final hasUpdate = updateRes?.updateAvailable == true;
                      return Container(
                        padding: const EdgeInsets.all(14),
                        decoration: BoxDecoration(
                          color: Theme.of(context).cardColor,
                          borderRadius: BorderRadius.circular(14),
                          border: Border.all(
                            color: hasUpdate
                                ? AppColors.primaryLight.withAlpha(140)
                                : AppColors.darkBorder,
                          ),
                        ),
                        child: Row(
                          children: [
                            Container(
                              padding: const EdgeInsets.all(8),
                              decoration: BoxDecoration(
                                color: AppColors.primary.withAlpha(30),
                                borderRadius: BorderRadius.circular(10),
                              ),
                              child: Icon(
                                hasUpdate ? Icons.system_update : Icons.system_update_alt,
                                color: hasUpdate ? AppColors.accent : AppColors.primaryLight,
                                size: 22,
                              ),
                            ),
                            const SizedBox(width: 12),
                            Expanded(
                              child: Column(
                                crossAxisAlignment: CrossAxisAlignment.start,
                                children: [
                                  const Text(
                                    'App Updates',
                                    style: TextStyle(fontSize: 14, fontWeight: FontWeight.bold),
                                  ),
                                  const SizedBox(height: 2),
                                  Text(
                                    hasUpdate
                                        ? 'v${updateRes!.latestVersion} available (Installed v$_appVersion)'
                                        : 'Installed: v$_appVersion',
                                    style: const TextStyle(
                                      fontSize: 12,
                                      color: Color(0xFF94A3B8),
                                    ),
                                  ),
                                ],
                              ),
                            ),
                            FilledButton(
                              onPressed: () => AppUpdateDialog.show(context),
                              child: Text(hasUpdate ? 'Update' : 'Check for Updates'),
                            ),
                          ],
                        ),
                      );
                    },
                  ),

                  const SizedBox(height: 20),

                  // How It Works Guide
                  Container(
                    padding: const EdgeInsets.all(14),
                    decoration: BoxDecoration(
                      color: Theme.of(context).cardColor,
                      borderRadius: BorderRadius.circular(14),
                      border: Border.all(color: AppColors.darkBorder),
                    ),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        const Row(
                          children: [
                            Icon(Icons.info_outline, size: 16, color: Colors.blueAccent),
                            SizedBox(width: 8),
                            Text(
                              'How Desktop-to-Mobile Sync & Restore Works',
                              style: TextStyle(fontSize: 13, fontWeight: FontWeight.bold),
                            ),
                          ],
                        ),
                        const SizedBox(height: 8),
                        _buildStep(
                          '1',
                          'Wi-Fi LAN Sync: Connect on port 8766 with your Desktop username/email and password.',
                        ),
                        _buildStep(
                          '2',
                          'Google Drive: Copy your Desktop OAuth Client ID & Secret over Wi-Fi (or enter them once), then tap Sign in with Google.',
                        ),
                        _buildStep(
                          '3',
                          'Backups are decrypted in the background, verified for integrity before swapping, and all screens refresh automatically.',
                        ),
                      ],
                    ),
                  ),
                ],
              ),
            ),
    );
  }

  Widget _buildInfoRow(String label, String value) {
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 4),
      child: Row(
        mainAxisAlignment: MainAxisAlignment.spaceBetween,
        children: [
          Text(label, style: const TextStyle(fontSize: 12.5, color: Color(0xFF94A3B8))),
          Flexible(
            child: Text(
              value,
              textAlign: TextAlign.right,
              style: const TextStyle(fontSize: 12.5, fontWeight: FontWeight.bold),
            ),
          ),
        ],
      ),
    );
  }

  Widget _buildStatChip(String label, String count) {
    return Expanded(
      child: Container(
        padding: const EdgeInsets.symmetric(vertical: 6),
        decoration: BoxDecoration(
          color: AppColors.darkSurface,
          borderRadius: BorderRadius.circular(8),
          border: Border.all(color: AppColors.darkBorder),
        ),
        alignment: Alignment.center,
        child: Text(
          '$count $label',
          style: const TextStyle(
            fontSize: 11.5,
            fontWeight: FontWeight.w600,
            color: AppColors.accent,
          ),
        ),
      ),
    );
  }

  Widget _buildStep(String number, String text) {
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 4),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Container(
            width: 18,
            height: 18,
            alignment: Alignment.center,
            decoration: BoxDecoration(
              color: Colors.blueAccent.withAlpha(40),
              shape: BoxShape.circle,
            ),
            child: Text(
              number,
              style: const TextStyle(
                fontSize: 10,
                fontWeight: FontWeight.bold,
                color: Colors.blueAccent,
              ),
            ),
          ),
          const SizedBox(width: 8),
          Expanded(
            child: Text(
              text,
              style: const TextStyle(fontSize: 12, color: Color(0xFF94A3B8), height: 1.3),
            ),
          ),
        ],
      ),
    );
  }
}

class _ConnectionSettingsDialog extends StatefulWidget {
  final int initialTabIndex;
  final String initialPassphrase;
  final Future<void> Function(String serverUrl, String email, String password) onDirectSync;
  final Future<void> Function() onRefreshState;
  final void Function(String message, Color color) onShowMessage;

  const _ConnectionSettingsDialog({
    required this.initialTabIndex,
    required this.initialPassphrase,
    required this.onDirectSync,
    required this.onRefreshState,
    required this.onShowMessage,
  });

  @override
  State<_ConnectionSettingsDialog> createState() => _ConnectionSettingsDialogState();
}

class _ConnectionSettingsDialogState extends State<_ConnectionSettingsDialog> {
  late final TextEditingController _serverUrlCtrl;
  late final TextEditingController _directEmailCtrl;
  late final TextEditingController _directPassCtrl;
  late final TextEditingController _cIdCtrl;
  late final TextEditingController _cSecCtrl;
  late final TextEditingController _rTokenCtrl;
  late final TextEditingController _manualTokenCtrl;
  late final TextEditingController _callbackPasteCtrl;

  bool _obscureDirectPass = true;
  bool _obscureSecret = true;
  bool _signingInDrive = false;
  bool _copyingFromPc = false;
  bool _showManualFallback = false;
  String? _driveInlineError;

  @override
  void initState() {
    super.initState();
    final gdrive = SyncService.instance.gdrive;
    final mobileSync = SyncService.instance.mobileSync;
    _serverUrlCtrl = TextEditingController(text: mobileSync.effectiveServerUrl);
    _directEmailCtrl = TextEditingController(text: mobileSync.effectiveEmail);
    _directPassCtrl = TextEditingController(text: widget.initialPassphrase);
    _cIdCtrl = TextEditingController(text: gdrive.effectiveClientId);
    _cSecCtrl = TextEditingController(text: gdrive.effectiveClientSecret);
    _rTokenCtrl = TextEditingController(text: gdrive.effectiveRefreshToken);
    _manualTokenCtrl = TextEditingController();
    _callbackPasteCtrl = TextEditingController();
  }

  @override
  void dispose() {
    if (_signingInDrive) {
      SyncService.instance.gdrive.cancelSignIn();
    }
    _serverUrlCtrl.dispose();
    _directEmailCtrl.dispose();
    _directPassCtrl.dispose();
    _cIdCtrl.dispose();
    _cSecCtrl.dispose();
    _rTokenCtrl.dispose();
    _manualTokenCtrl.dispose();
    _callbackPasteCtrl.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final gdrive = SyncService.instance.gdrive;
    final mobileSync = SyncService.instance.mobileSync;

    return PopScope(
      onPopInvokedWithResult: (didPop, _) {
        if (didPop && _signingInDrive) {
          gdrive.cancelSignIn();
        }
      },
      child: DefaultTabController(
        length: 2,
        initialIndex: widget.initialTabIndex,
        child: AlertDialog(
          backgroundColor: AppColors.darkCard,
          shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(16)),
          titlePadding: const EdgeInsets.fromLTRB(20, 16, 20, 0),
          contentPadding: const EdgeInsets.fromLTRB(20, 12, 20, 16),
          title: const Column(
            children: [
              Row(
                children: [
                  Icon(Icons.sync_alt, color: AppColors.accent, size: 22),
                  SizedBox(width: 8),
                  Text(
                    'Sync & Connection Options',
                    style: TextStyle(fontSize: 16, fontWeight: FontWeight.bold),
                  ),
                ],
              ),
              SizedBox(height: 12),
              TabBar(
                indicatorColor: AppColors.primary,
                labelColor: Colors.white,
                unselectedLabelColor: Color(0xFF94A3B8),
                labelStyle: TextStyle(fontSize: 12.5, fontWeight: FontWeight.bold),
                tabs: [
                  Tab(icon: Icon(Icons.password, size: 18), text: 'Email & Password'),
                  Tab(icon: Icon(Icons.cloud_outlined, size: 18), text: 'Google Drive'),
                ],
              ),
            ],
          ),
          content: SizedBox(
            width: double.maxFinite,
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxHeight: 420),
              child: TabBarView(
                children: [
                  SingleChildScrollView(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        const SizedBox(height: 10),
                        Container(
                          padding: const EdgeInsets.all(10),
                          decoration: BoxDecoration(
                            color: AppColors.primary.withAlpha(25),
                            borderRadius: BorderRadius.circular(8),
                            border: Border.all(color: AppColors.primary.withAlpha(70)),
                          ),
                          child: const Row(
                            children: [
                              Icon(Icons.bolt, color: AppColors.accent, size: 18),
                              SizedBox(width: 8),
                              Expanded(
                                child: Text(
                                  'Sync directly with Desktop Import Manager over Wi-Fi.',
                                  style: TextStyle(fontSize: 11.5, color: Color(0xFFCBD5E1)),
                                ),
                              ),
                            ],
                          ),
                        ),
                        const SizedBox(height: 12),
                        TextField(
                          controller: _serverUrlCtrl,
                          decoration: const InputDecoration(
                            labelText: 'Desktop Server Address / IP',
                            hintText: 'http://192.168.1.5:8766',
                            prefixIcon: Icon(Icons.lan_outlined, size: 18),
                            isDense: true,
                          ),
                        ),
                        const SizedBox(height: 8),
                        TextField(
                          controller: _directEmailCtrl,
                          decoration: const InputDecoration(
                            labelText: 'Email or Username',
                            hintText: 'admin or user@gmail.com',
                            prefixIcon: Icon(Icons.person_outline, size: 18),
                            isDense: true,
                          ),
                        ),
                        const SizedBox(height: 8),
                        TextField(
                          controller: _directPassCtrl,
                          obscureText: _obscureDirectPass,
                          decoration: InputDecoration(
                            labelText: 'Password or Backup Passphrase',
                            prefixIcon: const Icon(Icons.lock_outline, size: 18),
                            isDense: true,
                            suffixIcon: IconButton(
                              icon: Icon(
                                _obscureDirectPass
                                    ? Icons.visibility_outlined
                                    : Icons.visibility_off_outlined,
                                size: 18,
                              ),
                              onPressed: () =>
                                  setState(() => _obscureDirectPass = !_obscureDirectPass),
                            ),
                          ),
                        ),
                        const SizedBox(height: 14),
                        ElevatedButton.icon(
                          icon: const Icon(Icons.login, size: 18),
                          label: const Text('Connect & Sync Live Data'),
                          style: ElevatedButton.styleFrom(
                            backgroundColor: AppColors.primary,
                            foregroundColor: Colors.white,
                            padding: const EdgeInsets.symmetric(vertical: 12),
                            shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(10)),
                          ),
                          onPressed: () async {
                            final url = _serverUrlCtrl.text.trim();
                            final email = _directEmailCtrl.text.trim();
                            final pass = _directPassCtrl.text.trim();
                            Navigator.pop(context);
                            await widget.onDirectSync(url, email, pass);
                          },
                        ),
                        const SizedBox(height: 8),
                        OutlinedButton.icon(
                          icon: const Icon(Icons.network_check, size: 18),
                          label: const Text('Test Server Connection'),
                          style: OutlinedButton.styleFrom(
                            foregroundColor: const Color(0xFFCBD5E1),
                            side: const BorderSide(color: AppColors.darkBorder),
                            padding: const EdgeInsets.symmetric(vertical: 10),
                            shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(10)),
                          ),
                          onPressed: () async {
                            try {
                              final status =
                                  await mobileSync.testConnection(_serverUrlCtrl.text.trim());
                              widget.onShowMessage(
                                '✓ Server Online: ${status['activeCompany'] ?? 'Desktop App'} (v${status['version']})',
                                AppColors.delivered,
                              );
                            } catch (e) {
                              widget.onShowMessage(
                                'Connection failed: ${e.toString().replaceAll('Exception: ', '')}',
                                AppColors.delayed,
                              );
                            }
                          },
                        ),
                      ],
                    ),
                  ),
                  SingleChildScrollView(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        const SizedBox(height: 10),
                        Container(
                          padding: const EdgeInsets.all(10),
                          decoration: BoxDecoration(
                            color: AppColors.darkSurface,
                            borderRadius: BorderRadius.circular(8),
                            border: Border.all(color: AppColors.darkBorder),
                          ),
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Row(
                                children: [
                                  Icon(
                                    gdrive.isAuthenticated ? Icons.check_circle : Icons.cloud_queue,
                                    color: gdrive.isAuthenticated
                                        ? AppColors.delivered
                                        : AppColors.accent,
                                    size: 16,
                                  ),
                                  const SizedBox(width: 6),
                                  Text(
                                    gdrive.isAuthenticated
                                        ? 'Google Drive Connected'
                                        : 'Sign In to Google Drive',
                                    style: TextStyle(
                                      fontWeight: FontWeight.bold,
                                      fontSize: 12.5,
                                      color: gdrive.isAuthenticated
                                          ? AppColors.delivered
                                          : Colors.white,
                                    ),
                                  ),
                                ],
                              ),
                              const SizedBox(height: 4),
                              Text(
                                gdrive.effectiveAccountEmail.isNotEmpty
                                    ? 'Account: ${gdrive.effectiveAccountEmail}'
                                    : 'Use the same Desktop OAuth Client ID & Secret as PC, or copy them over Wi-Fi.',
                                style: const TextStyle(fontSize: 11.5, color: Color(0xFFCBD5E1)),
                              ),
                            ],
                          ),
                        ),
                        const SizedBox(height: 10),
                        OutlinedButton.icon(
                          icon: _copyingFromPc
                              ? const SizedBox(
                                  width: 16,
                                  height: 16,
                                  child: CircularProgressIndicator(strokeWidth: 2),
                                )
                              : const Icon(Icons.wifi_tethering, size: 18),
                          label: const Text('Copy Drive Config from PC (Wi-Fi)'),
                          onPressed: _copyingFromPc || _signingInDrive
                              ? null
                              : () async {
                                  setState(() => _copyingFromPc = true);
                                  try {
                                    final cfg = await mobileSync.fetchDriveClientConfig(
                                      serverUrl: _serverUrlCtrl.text.trim(),
                                      email: _directEmailCtrl.text.trim().isNotEmpty
                                          ? _directEmailCtrl.text.trim()
                                          : null,
                                      password: _directPassCtrl.text.trim().isNotEmpty
                                          ? _directPassCtrl.text.trim()
                                          : null,
                                    );
                                    _cIdCtrl.text = cfg['clientId'] ?? '';
                                    _cSecCtrl.text = cfg['clientSecret'] ?? '';
                                    await gdrive.setClientCredentials(
                                      clientId: _cIdCtrl.text,
                                      clientSecret: _cSecCtrl.text,
                                    );
                                    widget.onShowMessage(
                                      '✓ Copied Drive OAuth Client ID & Secret from PC. Tap Sign in with Google.',
                                      AppColors.delivered,
                                    );
                                  } catch (e) {
                                    widget.onShowMessage(
                                      'Copy from PC failed: ${e.toString().replaceAll('Exception: ', '')}',
                                      AppColors.delayed,
                                    );
                                  } finally {
                                    if (mounted) {
                                      setState(() => _copyingFromPc = false);
                                    }
                                  }
                                },
                        ),
                        const SizedBox(height: 10),
                        TextField(
                          controller: _cIdCtrl,
                          decoration: const InputDecoration(
                            labelText: 'OAuth Client ID',
                            hintText: '123456-abc.apps.googleusercontent.com',
                            isDense: true,
                          ),
                        ),
                        const SizedBox(height: 8),
                        TextField(
                          controller: _cSecCtrl,
                          obscureText: _obscureSecret,
                          decoration: InputDecoration(
                            labelText: 'OAuth Client Secret',
                            isDense: true,
                            suffixIcon: IconButton(
                              icon: Icon(
                                _obscureSecret
                                    ? Icons.visibility_outlined
                                    : Icons.visibility_off_outlined,
                                size: 18,
                              ),
                              onPressed: () => setState(() => _obscureSecret = !_obscureSecret),
                            ),
                          ),
                        ),
                        const SizedBox(height: 12),
                        ElevatedButton.icon(
                          icon: _signingInDrive
                              ? const SizedBox(
                                  width: 16,
                                  height: 16,
                                  child: CircularProgressIndicator(
                                    strokeWidth: 2,
                                    color: Colors.white,
                                  ),
                                )
                              : const Icon(Icons.login, size: 18),
                          label: Text(
                            _signingInDrive
                                ? 'Waiting for Google Sign-In...'
                                : 'Sign in with Google',
                          ),
                          style: ElevatedButton.styleFrom(
                            backgroundColor: AppColors.primary,
                            foregroundColor: Colors.white,
                            padding: const EdgeInsets.symmetric(vertical: 12),
                            shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(10)),
                          ),
                          onPressed: _signingInDrive
                              ? null
                              : () async {
                                  final nav = Navigator.of(context);
                                  _callbackPasteCtrl.clear();
                                  setState(() {
                                    _signingInDrive = true;
                                    _driveInlineError = null;
                                  });
                                  try {
                                    final signedEmail = await gdrive.signInWithBrowser(
                                      clientId: _cIdCtrl.text.trim(),
                                      clientSecret: _cSecCtrl.text.trim(),
                                    );
                                    await widget.onRefreshState();
                                    if (mounted) {
                                      nav.pop();
                                      widget.onShowMessage(
                                        '✓ Connected Google Drive${signedEmail.isNotEmpty ? ' as $signedEmail' : ''}!',
                                        AppColors.delivered,
                                      );
                                    }
                                  } catch (e) {
                                    final msg =
                                        'Google Sign-In error: ${e.toString().replaceAll('Exception: ', '')}';
                                    if (mounted) {
                                      setState(() => _driveInlineError = msg);
                                    }
                                    widget.onShowMessage(
                                      msg,
                                      AppColors.delayed,
                                    );
                                  } finally {
                                    if (mounted) {
                                      setState(() => _signingInDrive = false);
                                    }
                                  }
                                },
                        ),
                        if (_driveInlineError != null) ...[
                          const SizedBox(height: 8),
                          Container(
                            padding: const EdgeInsets.all(8),
                            decoration: BoxDecoration(
                              color: AppColors.delayed.withValues(alpha: 0.12),
                              borderRadius: BorderRadius.circular(8),
                              border: Border.all(
                                color: AppColors.delayed.withValues(alpha: 0.4),
                              ),
                            ),
                            child: Text(
                              _driveInlineError!,
                              style: const TextStyle(fontSize: 11, color: AppColors.delayed),
                            ),
                          ),
                        ],
                        if (_signingInDrive) ...[
                          const SizedBox(height: 8),
                          Container(
                            padding: const EdgeInsets.all(10),
                            decoration: BoxDecoration(
                              color: AppColors.darkSurface,
                              borderRadius: BorderRadius.circular(8),
                              border: Border.all(color: AppColors.darkBorder),
                            ),
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.stretch,
                              children: [
                                const Text(
                                  'If the browser shows a timeout on 127.0.0.1, copy the callback URL from the browser address bar and paste it here:',
                                  style: TextStyle(fontSize: 10.5, color: Color(0xFF94A3B8)),
                                ),
                                const SizedBox(height: 6),
                                TextField(
                                  controller: _callbackPasteCtrl,
                                  style: const TextStyle(fontSize: 11, color: Colors.white),
                                  decoration: InputDecoration(
                                    hintText: 'http://127.0.0.1:.../callback?state=...&code=...',
                                    hintStyle: const TextStyle(fontSize: 10.5, color: Color(0xFF64748B)),
                                    isDense: true,
                                    filled: true,
                                    fillColor: AppColors.darkBackground,
                                    contentPadding: const EdgeInsets.symmetric(
                                      horizontal: 10,
                                      vertical: 8,
                                    ),
                                    border: OutlineInputBorder(
                                      borderRadius: BorderRadius.circular(8),
                                    ),
                                  ),
                                ),
                                const SizedBox(height: 6),
                                OutlinedButton.icon(
                                  icon: const Icon(Icons.link, size: 15),
                                  label: const Text('Complete from URL', style: TextStyle(fontSize: 12)),
                                  onPressed: () {
                                    try {
                                      setState(() => _driveInlineError = null);
                                      gdrive.completeSignInFromCallbackInput(
                                        _callbackPasteCtrl.text,
                                      );
                                    } catch (e) {
                                      setState(() {
                                        _driveInlineError =
                                            e.toString().replaceAll('Exception: ', '');
                                      });
                                    }
                                  },
                                ),
                              ],
                            ),
                          ),
                          const SizedBox(height: 6),
                          TextButton.icon(
                            icon: const Icon(Icons.close, size: 16),
                            label: const Text('Cancel Sign-In'),
                            onPressed: () => gdrive.cancelSignIn(),
                          ),
                        ],
                        const SizedBox(height: 8),
                        OutlinedButton.icon(
                          icon: const Icon(Icons.link_off, size: 18),
                          label: const Text('Disconnect'),
                          style: OutlinedButton.styleFrom(
                            foregroundColor: const Color(0xFFCBD5E1),
                            side: const BorderSide(color: AppColors.darkBorder),
                            padding: const EdgeInsets.symmetric(vertical: 10),
                            shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(10)),
                          ),
                          onPressed: _signingInDrive
                              ? null
                              : () async {
                                  final nav = Navigator.of(context);
                                  await gdrive.resetToDefaultCredentials();
                                  _cIdCtrl.clear();
                                  _cSecCtrl.clear();
                                  _rTokenCtrl.clear();
                                  await widget.onRefreshState();
                                  if (mounted) {
                                    nav.pop();
                                    widget.onShowMessage(
                                      '✓ Disconnected Google Drive',
                                      AppColors.delivered,
                                    );
                                  }
                                },
                        ),
                        TextButton.icon(
                          icon: Icon(
                            _showManualFallback ? Icons.expand_less : Icons.expand_more,
                            size: 18,
                          ),
                          label: Text(
                            _showManualFallback
                                ? 'Hide Manual Token Fallback'
                                : 'Manual Token Fallback',
                            style: const TextStyle(fontSize: 12),
                          ),
                          onPressed: () =>
                              setState(() => _showManualFallback = !_showManualFallback),
                        ),
                        if (_showManualFallback) ...[
                          TextField(
                            controller: _rTokenCtrl,
                            decoration: const InputDecoration(
                              labelText: 'OAuth Refresh Token',
                              isDense: true,
                            ),
                          ),
                          const SizedBox(height: 8),
                          TextField(
                            controller: _manualTokenCtrl,
                            decoration: const InputDecoration(
                              labelText: 'Manual Access Token (Optional)',
                              isDense: true,
                            ),
                          ),
                          const SizedBox(height: 8),
                          ElevatedButton(
                            style: ElevatedButton.styleFrom(
                              backgroundColor: AppColors.accent,
                              foregroundColor: Colors.black,
                            ),
                            onPressed: () async {
                              final nav = Navigator.of(context);
                              if (_manualTokenCtrl.text.trim().isNotEmpty) {
                                await gdrive.setAccessToken(_manualTokenCtrl.text.trim());
                              }
                              if (_rTokenCtrl.text.trim().isNotEmpty) {
                                await gdrive.setRefreshToken(_rTokenCtrl.text.trim());
                              }
                              await gdrive.setClientCredentials(
                                clientId: _cIdCtrl.text.trim(),
                                clientSecret: _cSecCtrl.text.trim(),
                              );
                              await widget.onRefreshState();
                              if (mounted) {
                                nav.pop();
                              }
                            },
                            child: const Text('Save Manual Tokens'),
                          ),
                        ],
                      ],
                    ),
                  ),
                ],
              ),
            ),
          ),
          actions: [
            TextButton(
              onPressed: () {
                if (_signingInDrive) {
                  gdrive.cancelSignIn();
                }
                Navigator.pop(context);
              },
              child: const Text('Close'),
            ),
          ],
        ),
      ),
    );
  }
}
