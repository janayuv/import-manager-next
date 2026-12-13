import type { Page } from '@playwright/test';

export interface AuditRoute {
  slug: string;
  path: string;
}

export interface UnknownWailsMethodEvent {
  methodId: number;
  methodName: string;
}

export interface WailsMockOptions {
  mockMap?: Record<string, unknown>;
  isUnauth?: () => boolean;
  onUnknownMethod?: (event: UnknownWailsMethodEvent) => void;
}

export declare const AUDIT_ROUTES: AuditRoute[];
export declare function getWailsMethodNameMap(): Map<string, string>;
export declare function resolveWailsMethodName(methodID: number | string): string;
export declare function createWailsMockMap(): Record<string, unknown>;
export declare function installWailsRuntimeMock(
  page: Page,
  options?: WailsMockOptions,
): Promise<Record<string, unknown>>;
