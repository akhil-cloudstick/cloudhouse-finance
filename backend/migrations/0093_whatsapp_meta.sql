-- +migrate Up

-- WhatsApp through Meta's Cloud API (common/wameta; the same tables in POS). business_id is the tenant id. These
-- tables are read across businesses by the webhook and the send queue, so they have no row-level security: every
-- business-facing query filters on business_id itself.

-- What super admin sets per business. No row = defaults (own number not allowed, product's free allowance and price).
CREATE TABLE IF NOT EXISTS wa_business_settings (
	business_id BIGINT PRIMARY KEY,
	own_number_allowed BOOLEAN NOT NULL DEFAULT FALSE,
	free_per_month INTEGER NOT NULL DEFAULT 0,
	price NUMERIC(10,4),
	fee NUMERIC(10,4),
	send_via VARCHAR(10) NOT NULL DEFAULT '',
	updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- The numbers we send from: the shared one (business_id 0) and businesses' own.
CREATE TABLE IF NOT EXISTS wa_numbers (
	id BIGSERIAL PRIMARY KEY,
	business_id BIGINT NOT NULL DEFAULT 0,
	shop_id BIGINT NOT NULL DEFAULT 0,
	mode VARCHAR(10) NOT NULL DEFAULT 'shared',
	waba_id VARCHAR(40) NOT NULL DEFAULT '',
	phone_number_id VARCHAR(40) NOT NULL,
	display_phone VARCHAR(30) NOT NULL DEFAULT '',
	display_name VARCHAR(160) NOT NULL DEFAULT '',
	name_status VARCHAR(40) NOT NULL DEFAULT '',
	quality VARCHAR(20) NOT NULL DEFAULT '',
	tier VARCHAR(30) NOT NULL DEFAULT '',
	token_enc TEXT NOT NULL DEFAULT '',
	status VARCHAR(20) NOT NULL DEFAULT 'connected',
	templates_ready BOOLEAN NOT NULL DEFAULT FALSE,
	created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_wa_numbers_phone ON wa_numbers (phone_number_id);
CREATE INDEX IF NOT EXISTS ix_wa_numbers_business ON wa_numbers (business_id, shop_id);

-- Every message out and in. The usage report and the invoice amounts come from here.
CREATE TABLE IF NOT EXISTS wa_messages (
	id BIGSERIAL PRIMARY KEY,
	business_id BIGINT NOT NULL DEFAULT 0,
	shop_id BIGINT NOT NULL DEFAULT 0,
	phone_number_id VARCHAR(40) NOT NULL DEFAULT '',
	number_mode VARCHAR(10) NOT NULL DEFAULT 'shared',
	phone VARCHAR(20) NOT NULL,
	direction VARCHAR(3) NOT NULL,
	kind VARCHAR(16) NOT NULL DEFAULT '',
	event VARCHAR(40) NOT NULL DEFAULT '',
	template VARCHAR(80) NOT NULL DEFAULT '',
	body TEXT NOT NULL DEFAULT '',
	vars TEXT NOT NULL DEFAULT '',
	related_type VARCHAR(30) NOT NULL DEFAULT '',
	related_id BIGINT NOT NULL DEFAULT 0,
	wamid VARCHAR(128),
	status VARCHAR(12) NOT NULL,
	priority SMALLINT NOT NULL DEFAULT 2,
	attempts SMALLINT NOT NULL DEFAULT 0,
	next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	error VARCHAR(500) NOT NULL DEFAULT '',
	category VARCHAR(30) NOT NULL DEFAULT '',
	billable BOOLEAN NOT NULL DEFAULT FALSE,
	meta_cost NUMERIC(10,4) NOT NULL DEFAULT 0,
	charge_to VARCHAR(10) NOT NULL DEFAULT 'business',
	reply_to_id BIGINT,
	created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	sent_at TIMESTAMPTZ,
	updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_wa_messages_wamid ON wa_messages (wamid) WHERE wamid IS NOT NULL;
CREATE INDEX IF NOT EXISTS ix_wa_messages_due ON wa_messages (priority, id) WHERE status = 'queued';
CREATE INDEX IF NOT EXISTS ix_wa_messages_business ON wa_messages (business_id, created_at);
CREATE INDEX IF NOT EXISTS ix_wa_messages_phone ON wa_messages (phone_number_id, phone, created_at);
CREATE INDEX IF NOT EXISTS ix_wa_messages_held ON wa_messages (phone_number_id, phone) WHERE status = 'held';

-- A customer as seen from one of our numbers: their last message opens a free 24-hour session.
CREATE TABLE IF NOT EXISTS wa_contacts (
	phone_number_id VARCHAR(40) NOT NULL,
	phone VARCHAR(20) NOT NULL,
	name VARCHAR(160) NOT NULL DEFAULT '',
	last_inbound_at TIMESTAMPTZ,
	last_auto_reply_at TIMESTAMPTZ,
	pending_pick BOOLEAN NOT NULL DEFAULT FALSE,
	updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	PRIMARY KEY (phone_number_id, phone)
);

-- [Stop reminders] / [Stop offers]: per business, per customer.
CREATE TABLE IF NOT EXISTS wa_optouts (
	business_id BIGINT NOT NULL,
	phone VARCHAR(20) NOT NULL,
	kind VARCHAR(20) NOT NULL,
	created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	PRIMARY KEY (business_id, phone, kind)
);

-- Template approvals per WhatsApp account.
CREATE TABLE IF NOT EXISTS wa_templates (
	waba_id VARCHAR(40) NOT NULL,
	name VARCHAR(80) NOT NULL,
	language VARCHAR(10) NOT NULL,
	category VARCHAR(20) NOT NULL DEFAULT '',
	status VARCHAR(20) NOT NULL DEFAULT '',
	event VARCHAR(40) NOT NULL DEFAULT '',
	reason VARCHAR(250) NOT NULL DEFAULT '',
	updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	PRIMARY KEY (waba_id, name, language)
);

-- The product's price list, one row: Meta's rate per category (INR, India rate card) and our defaults.
CREATE TABLE IF NOT EXISTS wa_rates (
	id SMALLINT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
	marketing NUMERIC(10,4) NOT NULL DEFAULT 0,
	utility NUMERIC(10,4) NOT NULL DEFAULT 0,
	authentication NUMERIC(10,4) NOT NULL DEFAULT 0,
	default_price NUMERIC(10,4) NOT NULL DEFAULT 0,
	default_fee NUMERIC(10,4) NOT NULL DEFAULT 0,
	default_free INTEGER NOT NULL DEFAULT 0,
	updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO wa_rates (id, marketing, utility, authentication, default_price, default_fee, default_free)
VALUES (1, 0.7846, 0.1150, 0.1150, 0.20, 0.05, 0)
ON CONFLICT (id) DO NOTHING;

-- One-time links for the own-number signup page.
CREATE TABLE IF NOT EXISTS wa_connect_codes (
	code VARCHAR(64) PRIMARY KEY,
	business_id BIGINT NOT NULL,
	shop_id BIGINT NOT NULL DEFAULT 0,
	user_id BIGINT NOT NULL DEFAULT 0,
	expires_at TIMESTAMPTZ NOT NULL,
	used_at TIMESTAMPTZ
);

-- +migrate Down

DROP TABLE IF EXISTS wa_connect_codes;
DROP TABLE IF EXISTS wa_rates;
DROP TABLE IF EXISTS wa_templates;
DROP TABLE IF EXISTS wa_optouts;
DROP TABLE IF EXISTS wa_contacts;
DROP TABLE IF EXISTS wa_messages;
DROP TABLE IF EXISTS wa_numbers;
DROP TABLE IF EXISTS wa_business_settings;
