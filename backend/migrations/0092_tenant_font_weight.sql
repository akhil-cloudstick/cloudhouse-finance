-- +migrate Up
-- Body text weight chosen in the Branding step (regular | medium | bold). Add-only: NULL/empty means regular.
ALTER TABLE public.tenants ADD COLUMN IF NOT EXISTS font_weight character varying(20);
