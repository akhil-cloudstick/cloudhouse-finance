-- +migrate Up
-- The Branding step's "Letters avatar" switch, the same as CloudHouse POS: with no logo of its own, a business shows
-- its name's letters as a badge (true) or no badge at all (false). Existing businesses keep the letters they show now.
ALTER TABLE public.tenants ADD COLUMN IF NOT EXISTS logo_avatar boolean NOT NULL DEFAULT true;

-- +migrate Down
ALTER TABLE public.tenants DROP COLUMN IF EXISTS logo_avatar;
