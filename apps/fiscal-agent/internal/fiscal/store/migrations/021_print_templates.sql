-- Local print templates (docs/fiscal-print-template-editor.zh.md).
-- Stores per-store visual layout templates (JSON). Never modifies frozen invoice payloads.

CREATE TABLE IF NOT EXISTS print_templates (
  id TEXT PRIMARY KEY NOT NULL,
  store_id TEXT NOT NULL,
  template_scope TEXT NOT NULL,
  name TEXT NOT NULL,
  base_preset TEXT NOT NULL,
  schema_version INTEGER NOT NULL DEFAULT 1,
  template_json TEXT NOT NULL,
  is_active INTEGER NOT NULL DEFAULT 0,
  version INTEGER NOT NULL DEFAULT 1,
  updated_by TEXT,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_print_templates_active_scope
  ON print_templates(store_id, template_scope)
  WHERE is_active = 1;

CREATE INDEX IF NOT EXISTS idx_print_templates_store_scope
  ON print_templates(store_id, template_scope, updated_at DESC);
