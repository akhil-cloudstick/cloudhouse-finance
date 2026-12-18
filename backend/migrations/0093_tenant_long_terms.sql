-- +migrate Up
-- Per-client switch: print the long Terms & Conditions on the KML pledge agreement (bond) instead of the short declaration.
-- Add-only, default off, so every existing business keeps its current bond.
ALTER TABLE public.tenants ADD COLUMN IF NOT EXISTS long_terms boolean NOT NULL DEFAULT false;
