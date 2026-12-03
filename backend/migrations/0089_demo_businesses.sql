-- +migrate Up
-- Production / Demo businesses. A demo business works like any other until demo_expires_at passes; after that
-- its business users are blocked (super admin access is unaffected) until the demo is extended or converted.
ALTER TABLE public.tenants ADD COLUMN IF NOT EXISTS access_mode text NOT NULL DEFAULT 'production';
ALTER TABLE public.tenants ADD COLUMN IF NOT EXISTS demo_expires_at timestamp with time zone;
-- +migrate StatementBegin
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'tenants_access_mode_check') THEN
    ALTER TABLE public.tenants ADD CONSTRAINT tenants_access_mode_check CHECK (access_mode IN ('production', 'demo'));
  END IF;
END
$$;
-- +migrate StatementEnd
CREATE INDEX IF NOT EXISTS idx_tenants_access_mode ON public.tenants USING btree (access_mode) WHERE access_mode = 'demo';

-- Small platform-wide key/value settings (not per business).
CREATE TABLE IF NOT EXISTS public.platform_settings (
	key text PRIMARY KEY,
	value text NOT NULL,
	updated_at timestamp with time zone NOT NULL DEFAULT now()
);
INSERT INTO public.platform_settings (key, value) VALUES ('demo_default_days', '7') ON CONFLICT (key) DO NOTHING;

-- +migrate Down
DROP TABLE IF EXISTS public.platform_settings;
DROP INDEX IF EXISTS public.idx_tenants_access_mode;
ALTER TABLE public.tenants DROP CONSTRAINT IF EXISTS tenants_access_mode_check;
ALTER TABLE public.tenants DROP COLUMN IF EXISTS demo_expires_at;
ALTER TABLE public.tenants DROP COLUMN IF EXISTS access_mode;
