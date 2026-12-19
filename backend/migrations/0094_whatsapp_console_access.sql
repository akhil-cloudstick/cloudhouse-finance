-- +migrate Up

-- Which ERP console users may manage WhatsApp (common/wameta/console.go; the same table in POS). Recorded at each ERP
-- sign-in from the ERP permission "can manage software whatsapp". The product's own super admins are not listed: they always may.
CREATE TABLE IF NOT EXISTS wa_console_access (
	super_admin_id BIGINT PRIMARY KEY,
	allowed BOOLEAN NOT NULL DEFAULT FALSE,
	updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +migrate Down

DROP TABLE IF EXISTS wa_console_access;
