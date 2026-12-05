-- +migrate Up
-- Plans shared with the CloudHouse ERP (plan sync contract v1, kind "gold-finance"). A tier is one plan; the ERP keeps
-- the same plan as a software product variant. license_price_paise / amc_paise are that plan's licence price and AMC.
-- They are NOT the Razorpay subscription price (price_in_paise / razorpay_plan_id), which the sync never touches.
-- erp_plan_id is the ERP's variant id (NULL until the ERP has seen the plan). sync_state is 'pending' while a change
-- made here waits in plan_sync_outbox to reach the ERP; sync_error is the last delivery error. Add-only: no row changes.
ALTER TABLE public.tiers ADD COLUMN IF NOT EXISTS license_price_paise bigint NOT NULL DEFAULT 0;
ALTER TABLE public.tiers ADD COLUMN IF NOT EXISTS amc_paise bigint NOT NULL DEFAULT 0;
ALTER TABLE public.tiers ADD COLUMN IF NOT EXISTS erp_plan_id bigint;
ALTER TABLE public.tiers ADD COLUMN IF NOT EXISTS sync_state character varying(10) NOT NULL DEFAULT 'synced';
ALTER TABLE public.tiers ADD COLUMN IF NOT EXISTS sync_error text NOT NULL DEFAULT '';
-- +migrate StatementBegin
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'tiers_sync_state_check') THEN
    ALTER TABLE public.tiers ADD CONSTRAINT tiers_sync_state_check CHECK (sync_state IN ('synced', 'pending'));
  END IF;
END
$$;
-- +migrate StatementEnd
CREATE UNIQUE INDEX IF NOT EXISTS uq_tiers_erp_plan_id ON public.tiers USING btree (erp_plan_id) WHERE (erp_plan_id IS NOT NULL);

-- "Save here, sync later": a tier change made here is committed together with one row in this table, then delivered to
-- the ERP straight away and, while the ERP cannot be reached, retried every minute with backoff until it succeeds.
-- plan_id is the local tiers.id (kept after a delete, so no foreign key). An upsert is rebuilt from the tier at delivery
-- time; a delete is sent from the payload stored here.
CREATE TABLE IF NOT EXISTS public.plan_sync_outbox (
	id bigserial PRIMARY KEY,
	plan_id bigint NOT NULL,
	event character varying(10) NOT NULL CHECK (event IN ('upsert', 'delete')),
	payload jsonb NOT NULL DEFAULT '{}'::jsonb,
	attempts integer NOT NULL DEFAULT 0,
	last_error text NOT NULL DEFAULT '',
	next_attempt_at timestamp with time zone NOT NULL DEFAULT now(),
	created_at timestamp with time zone NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_plan_sync_outbox_plan_id ON public.plan_sync_outbox USING btree (plan_id, id);
CREATE INDEX IF NOT EXISTS idx_plan_sync_outbox_next_attempt_at ON public.plan_sync_outbox USING btree (next_attempt_at);

-- +migrate Down
DROP TABLE IF EXISTS public.plan_sync_outbox;
DROP INDEX IF EXISTS public.uq_tiers_erp_plan_id;
ALTER TABLE public.tiers DROP CONSTRAINT IF EXISTS tiers_sync_state_check;
ALTER TABLE public.tiers DROP COLUMN IF EXISTS sync_error;
ALTER TABLE public.tiers DROP COLUMN IF EXISTS sync_state;
ALTER TABLE public.tiers DROP COLUMN IF EXISTS erp_plan_id;
ALTER TABLE public.tiers DROP COLUMN IF EXISTS amc_paise;
ALTER TABLE public.tiers DROP COLUMN IF EXISTS license_price_paise;
