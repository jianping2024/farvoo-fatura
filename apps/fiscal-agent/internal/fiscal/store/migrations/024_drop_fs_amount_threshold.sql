-- The FS ceiling is set by law (domain.ApplyFSLimit), not by the store. Nothing ever read this column.
ALTER TABLE taxpayer_settings DROP COLUMN fs_amount_threshold;
