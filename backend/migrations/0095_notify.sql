-- +migrate Up

-- Messages by WhatsApp, SMS and email (common/notify; the same tables in POS). business_id is the tenant id. Read
-- across businesses by the send queue and the link page, so no row-level security: every business-facing query
-- filters on business_id itself.

-- Channels per business and message group: allowed by super admin, enabled by the business (comma lists). No row =
-- SMS only.
CREATE TABLE IF NOT EXISTS notify_channel_settings (
	business_id BIGINT NOT NULL,
	grp VARCHAR(30) NOT NULL,
	allowed VARCHAR(60) NOT NULL DEFAULT '',
	enabled VARCHAR(60) NOT NULL DEFAULT '',
	updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	PRIMARY KEY (business_id, grp)
);

-- Every SMS and email, queued then sent. The usage report and invoice amounts come from here.
CREATE TABLE IF NOT EXISTS notify_messages (
	id BIGSERIAL PRIMARY KEY,
	business_id BIGINT NOT NULL DEFAULT 0,
	shop_id BIGINT NOT NULL DEFAULT 0,
	channel VARCHAR(10) NOT NULL,
	event VARCHAR(40) NOT NULL DEFAULT '',
	grp VARCHAR(30) NOT NULL DEFAULT '',
	audience VARCHAR(10) NOT NULL DEFAULT 'customer',
	recipient VARCHAR(160) NOT NULL,
	recipient_name VARCHAR(160) NOT NULL DEFAULT '',
	subject VARCHAR(250) NOT NULL DEFAULT '',
	body TEXT NOT NULL DEFAULT '',
	html TEXT NOT NULL DEFAULT '',
	vars TEXT NOT NULL DEFAULT '',
	template VARCHAR(60) NOT NULL DEFAULT '',
	parts SMALLINT NOT NULL DEFAULT 1,
	status VARCHAR(10) NOT NULL,
	attempts SMALLINT NOT NULL DEFAULT 0,
	next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	error VARCHAR(500) NOT NULL DEFAULT '',
	provider_id VARCHAR(80) NOT NULL DEFAULT '',
	cost NUMERIC(10,4) NOT NULL DEFAULT 0,
	charge_to VARCHAR(10) NOT NULL DEFAULT 'business',
	related_type VARCHAR(30) NOT NULL DEFAULT '',
	related_id BIGINT NOT NULL DEFAULT 0,
	created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	sent_at TIMESTAMPTZ,
	updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS ix_notify_messages_due ON notify_messages (id) WHERE status = 'queued';
CREATE INDEX IF NOT EXISTS ix_notify_messages_business ON notify_messages (business_id, channel, created_at);

-- MSG91 template per event (DLT approved).
CREATE TABLE IF NOT EXISTS notify_sms_templates (
	event VARCHAR(40) PRIMARY KEY,
	template_id VARCHAR(60) NOT NULL DEFAULT '',
	dlt_id VARCHAR(40) NOT NULL DEFAULT '',
	text TEXT NOT NULL DEFAULT '',
	updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Secure links: only the token's hash is kept.
CREATE TABLE IF NOT EXISTS notify_links (
	id BIGSERIAL PRIMARY KEY,
	token_hash CHAR(64) NOT NULL,
	business_id BIGINT NOT NULL,
	shop_id BIGINT NOT NULL DEFAULT 0,
	kind VARCHAR(30) NOT NULL,
	record_id BIGINT NOT NULL,
	expires_at TIMESTAMPTZ NOT NULL,
	revoked_at TIMESTAMPTZ,
	views INTEGER NOT NULL DEFAULT 0,
	last_view_at TIMESTAMPTZ,
	created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_notify_links_token ON notify_links (token_hash);
CREATE INDEX IF NOT EXISTS ix_notify_links_record ON notify_links (business_id, kind, record_id);

-- Product defaults for SMS and email: free units a month, our price, MSG91's cost.
CREATE TABLE IF NOT EXISTS notify_rates (
	channel VARCHAR(10) PRIMARY KEY,
	free_per_month INTEGER NOT NULL DEFAULT 0,
	price NUMERIC(10,4) NOT NULL DEFAULT 0,
	cost NUMERIC(10,4) NOT NULL DEFAULT 0,
	updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- A business's own free allowance / price per channel (NULL = the default).
CREATE TABLE IF NOT EXISTS notify_business_rates (
	business_id BIGINT NOT NULL,
	channel VARCHAR(10) NOT NULL,
	free_per_month INTEGER,
	price NUMERIC(10,4),
	updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	PRIMARY KEY (business_id, channel)
);

-- One-time jobs (the switch-over that keeps WhatsApp businesses on WhatsApp).
CREATE TABLE IF NOT EXISTS notify_flags (
	key VARCHAR(60) PRIMARY KEY,
	done_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- A customer's email, for receipts and documents by email.
ALTER TABLE public.customers ADD COLUMN IF NOT EXISTS email VARCHAR(160) NOT NULL DEFAULT '';

-- +migrate Down

ALTER TABLE public.customers DROP COLUMN IF EXISTS email;
DROP TABLE IF EXISTS notify_flags;
DROP TABLE IF EXISTS notify_business_rates;
DROP TABLE IF EXISTS notify_rates;
DROP TABLE IF EXISTS notify_links;
DROP TABLE IF EXISTS notify_sms_templates;
DROP TABLE IF EXISTS notify_messages;
DROP TABLE IF EXISTS notify_channel_settings;
