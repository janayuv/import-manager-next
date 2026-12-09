-- Migration 0029: Fix-first workflow hardening
-- 1. Add updated_at column to shipments so ready-for-delivery sweeps record modification time.
-- 2. Disable rule-auto-assign-load-balance in workflow_decision_rules and record an immutable disabled env-prod version.
-- 3. Seed ready_for_delivery_last_sweep_date tracking key in app_metadata.

ALTER TABLE shipments ADD COLUMN updated_at TEXT;

UPDATE workflow_decision_rules
SET enabled = 0,
    updated_at = strftime('%Y-%m-%d %H:%M:%S', 'now', 'utc')
WHERE rule_id = 'rule-auto-assign-load-balance';

UPDATE workflow_rule_versions
SET is_active = 0
WHERE tenant_id = 'tenant-default'
  AND environment_id = 'env-prod'
  AND rule_id = 'rule-auto-assign-load-balance'
  AND is_active = 1
  AND EXISTS (SELECT 1 FROM workflow_decision_rules WHERE rule_id = 'rule-auto-assign-load-balance');

INSERT OR IGNORE INTO workflow_rule_versions (
    version_id,
    rule_id,
    tenant_id,
    environment_id,
    version_number,
    rule_definition_json,
    definition_sha256,
    created_by,
    created_at,
    is_active,
    change_reason
)
SELECT
    'rule-auto-assign-load-balance-v-m0029',
    r.rule_id,
    r.tenant_id,
    'env-prod',
    COALESCE((SELECT MAX(v.version_number) FROM workflow_rule_versions v WHERE v.rule_id = r.rule_id), 0) + 1,
    json_object(
        'ruleName', r.rule_name,
        'ruleType', r.rule_type,
        'conditionExpression', r.condition_expression,
        'actionType', r.action_type,
        'priority', r.priority,
        'enabled', 0
    ),
    '',
    'system',
    strftime('%Y-%m-%d %H:%M:%S', 'now', 'utc'),
    1,
    'Disabled AUTO_ASSIGN default rule in migration 0029'
FROM workflow_decision_rules r
WHERE r.rule_id = 'rule-auto-assign-load-balance';

INSERT OR IGNORE INTO workflow_rule_approvals (
    approval_id,
    rule_id,
    version_id,
    approved_by,
    approval_status,
    approval_time,
    requested_by,
    created_at,
    approved_definition_sha256
)
SELECT
    'appr-m0029-auto-assign',
    v.rule_id,
    v.version_id,
    'system',
    'APPROVED',
    strftime('%Y-%m-%d %H:%M:%S', 'now', 'utc'),
    'system',
    v.created_at,
    ''
FROM workflow_rule_versions v
WHERE v.version_id = 'rule-auto-assign-load-balance-v-m0029';

UPDATE workflow_environment_deployment_log
SET status = 'SUPERSEDED'
WHERE tenant_id = 'tenant-default'
  AND environment_id = 'env-prod'
  AND rule_id = 'rule-auto-assign-load-balance'
  AND status = 'DEPLOYED'
  AND EXISTS (SELECT 1 FROM workflow_rule_versions WHERE version_id = 'rule-auto-assign-load-balance-v-m0029');

INSERT OR IGNORE INTO workflow_environment_deployment_log (
    deployment_id,
    tenant_id,
    environment_id,
    rule_id,
    version_id,
    status,
    timestamp,
    details_json
)
SELECT
    'dep-m0029-auto-assign',
    v.tenant_id,
    'env-prod',
    v.rule_id,
    v.version_id,
    'DEPLOYED',
    strftime('%Y-%m-%d %H:%M:%S', 'now', 'utc'),
    '{"seededBy":"migration-0029"}'
FROM workflow_rule_versions v
WHERE v.version_id = 'rule-auto-assign-load-balance-v-m0029';

INSERT OR IGNORE INTO app_metadata (key, value)
VALUES ('ready_for_delivery_last_sweep_date', '');
