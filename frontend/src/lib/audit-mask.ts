const REDACTED = '[REDACTED]';

const SENSITIVE_KEY_NEEDLES = [
  'password',
  'secret',
  'token',
  'apikey',
  'totp',
  'otpauth',
  'recoverycode',
  'passphrase',
  'privatekey',
  'accesskey',
  'encryptionkey',
  'dbkey',
  'pinhash',
  'harddeletepin',
  'oauth',
  'credential',
  'authorization',
];

const HASH_PATTERN = /\$(?:argon2(?:id|i|d)|2[aby])\$\S+/g;
const SECRET_VALUE_PATTERN =
  /\b(?:otpauth:\/\/[^\s"']+|Bearer\s+[A-Za-z0-9._~+/=-]{8,}|sk-or-[A-Za-z0-9_-]{8,}|sk-ant-[A-Za-z0-9_-]{8,}|sk-proj-[A-Za-z0-9_-]{8,}|AIza[0-9A-Za-z_-]{20,}|ya29\.[0-9A-Za-z._-]{12,}|1\/\/[0-9A-Za-z_-]{16,})/gi;

export function isSensitiveAuditKey(name?: string | null): boolean {
  if (!name) return false;
  const norm = name.toLowerCase().replace(/[\s_.-]/g, '');
  if (!norm) return false;
  return SENSITIVE_KEY_NEEDLES.some((needle) => norm.includes(needle));
}

function maskStringValue(value: string, forceRedact: boolean): string {
  if (forceRedact && value.trim() !== '') {
    return REDACTED;
  }
  return value.replace(HASH_PATTERN, REDACTED).replace(SECRET_VALUE_PATTERN, REDACTED);
}

function redactJsonValue(value: unknown, rowIsSensitive: boolean): unknown {
  if (value === null || value === undefined) {
    return value;
  }
  if (Array.isArray(value)) {
    return value.map((item) => redactJsonValue(item, false));
  }
  if (typeof value === 'object') {
    const record = value as Record<string, unknown>;
    const keyRef = ['key', 'settingKey', 'setting_key', 'name', 'column']
      .map((field) => record[field])
      .find((v) => typeof v === 'string' && isSensitiveAuditKey(v)) as string | undefined;
    const redactValueField = rowIsSensitive || Boolean(keyRef);

    const out: Record<string, unknown> = {};
    for (const [k, v] of Object.entries(record)) {
      if (isSensitiveAuditKey(k) || (redactValueField && k.toLowerCase() === 'value')) {
        out[k] = v === null || v === undefined ? v : REDACTED;
      } else {
        out[k] = redactJsonValue(v, false);
      }
    }
    return out;
  }
  if (typeof value === 'string') {
    const trimmed = value.trim();
    if (trimmed.startsWith('{') || trimmed.startsWith('[')) {
      try {
        const parsed = JSON.parse(trimmed) as unknown;
        return JSON.stringify(redactJsonValue(parsed, rowIsSensitive));
      } catch {
        // Fall through to pattern masking
      }
    }
    return maskStringValue(value, rowIsSensitive);
  }
  return value;
}

export function maskAuditSnapshot(
  raw: string,
  context?: { tableName?: string; rowId?: string; entityId?: string },
): string {
  if (!raw || raw === '-') return raw;
  const tableLower = (context?.tableName ?? '').trim().toLowerCase();
  const rowIsSensitive =
    tableLower === 'users' ||
    (tableLower === 'app_settings' && isSensitiveAuditKey(context?.rowId)) ||
    isSensitiveAuditKey(context?.entityId);

  const trimmed = raw.trim();
  if (trimmed.startsWith('{') || trimmed.startsWith('[')) {
    try {
      const parsed = JSON.parse(trimmed) as unknown;
      return JSON.stringify(redactJsonValue(parsed, rowIsSensitive));
    } catch {
      // Fall through to pattern masking
    }
  }
  return maskStringValue(raw, rowIsSensitive);
}
