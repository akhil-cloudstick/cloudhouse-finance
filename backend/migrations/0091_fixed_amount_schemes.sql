-- +migrate Up
-- Fixed-Amount schemes and named extra charges. Add-only: every existing scheme and loan keeps today's behaviour
-- (eligibility_method defaults to 'ltv'; an empty/NULL loan.scheme_eligibility_method is read as 'ltv').
ALTER TABLE public.schemes ADD COLUMN IF NOT EXISTS eligibility_method character varying(20) NOT NULL DEFAULT 'ltv';
ALTER TABLE public.schemes ADD COLUMN IF NOT EXISTS fixed_rate_per_gram numeric(12,2) NOT NULL DEFAULT 0;
ALTER TABLE public.schemes ADD COLUMN IF NOT EXISTS additional_charges text;
ALTER TABLE public.loans ADD COLUMN IF NOT EXISTS scheme_eligibility_method character varying(20);
ALTER TABLE public.loans ADD COLUMN IF NOT EXISTS scheme_fixed_rate_per_gram numeric(12,2) DEFAULT 0;
ALTER TABLE public.loans ADD COLUMN IF NOT EXISTS additional_charges_applied text;
