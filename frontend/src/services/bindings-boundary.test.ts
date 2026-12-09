import fs from 'node:fs';
import path from 'node:path';
import { describe, expect, it } from 'vitest';

const SRC_ROOT = path.resolve(__dirname, '..');
const SERVICES_DIR = path.resolve(SRC_ROOT, 'services');

function walkTsFiles(dir: string): string[] {
  const entries = fs.readdirSync(dir, { withFileTypes: true });
  const files: string[] = [];
  for (const entry of entries) {
    const fullPath = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      files.push(...walkTsFiles(fullPath));
      continue;
    }
    if (entry.isFile() && /\.(ts|tsx)$/.test(entry.name)) {
      files.push(fullPath);
    }
  }
  return files;
}

describe('Wails bindings boundary', () => {
  it('forbids direct bindings/ imports outside frontend/src/services/ and *.test.* files', () => {
    const allFiles = walkTsFiles(SRC_ROOT);
    const violations: string[] = [];

    for (const filePath of allFiles) {
      const relFromSrc = path.relative(SRC_ROOT, filePath).replaceAll('\\', '/');
      if (relFromSrc.startsWith('services/') || /\.test\.(ts|tsx)$/.test(relFromSrc)) {
        continue;
      }

      const content = fs.readFileSync(filePath, 'utf8');
      if (/from\s+['"][^'"]*bindings\//.test(content) || /import\s*\(\s*['"][^'"]*bindings\//.test(content)) {
        violations.push(relFromSrc);
      }
    }

    expect(violations).toEqual([]);
  });

  it('requires every service module in frontend/src/services/ to wrap its bindings with wrapServiceBindings', () => {
    const serviceFiles = fs
      .readdirSync(SERVICES_DIR)
      .filter((name) => name.endsWith('.ts') && !name.includes('.test.'))
      .sort();

    expect(serviceFiles.length).toBeGreaterThanOrEqual(19);

    const unwrapped: string[] = [];
    for (const fileName of serviceFiles) {
      const content = fs.readFileSync(path.join(SERVICES_DIR, fileName), 'utf8');
      const usesBindingsOrRuntimeCall =
        /bindings\//.test(content) || /\bCall\.By(Name|ID)\b/.test(content);
      if (usesBindingsOrRuntimeCall && !/\bwrapServiceBindings\b/.test(content)) {
        unwrapped.push(fileName);
      }
    }

    expect(unwrapped).toEqual([]);
  });
});
