# Super admin changes to port into the ERP

The ERP's Gold Finance product page is the main copy of this super admin (see `CLAUDE.md`). Every change to the
super admin — `frontend/modules/superadmin/` (including `kit/`) or `backend/modules/SuperAdmin/` and the
migrations it needs — gets an entry here **in the same commit**, newest first. The lead ports entries marked
`Ported to ERP: no` and flips them to `yes`.

Entry format:

```
## YYYY-MM-DD — <one line: what changed, as the admin sees it>
- By: <name> · Commit: <short hash or branch>
- Files: <paths>            (write **kit** if anything under modules/superadmin/kit changed)
- API: <new/changed endpoint or request/response fields, or "none">
- Migration: <file, or "none">
- Notes: <defaults, anything the ERP copy must match>
- Ported to ERP: no
```

---

<!-- New entries go below this line, newest first. -->

## 2026-12-03 — Plans tab: "+ New plan", Edit and Delete for plans shared with the ERP; "Waiting to sync with the ERP"
- By: Claude (plan sync contract v1) · Commit: uncommitted (working tree on develop)
- Files: backend/modules/SuperAdmin/controllers/tier_plans.go, backend/modules/SuperAdmin/controllers/plan_sync.go,
  backend/modules/SuperAdmin/routers/super_admin.go, backend/common/models/tenant.go, backend/common/controllers/tenant.go,
  backend/config/env.go, backend/scheduler/scheduler.go, frontend/modules/superadmin/components/TierPlanModal.tsx,
  frontend/modules/superadmin/pages/SuperAdminDashboardPage.tsx, frontend/modules/superadmin/services/superadminService.ts,
  frontend/modules/superadmin/types/superadmin-types.ts, frontend/common/services/apiContract.ts (no kit change)
- API: new `POST /superadmin/users/:user_id/tiers`, `PATCH /superadmin/users/:user_id/tiers/:id`,
  `DELETE /superadmin/users/:user_id/tiers/:id` (`{name, branch_quota, is_active, license_price_paise, amc_paise, erp_plan_id?, reason}`;
  delete makes a plan in use inactive instead). Tiers gain `license_price_paise`, `amc_paise`, `erp_plan_id`, `sync_state`, `sync_error`.
  Header `X-Erp-Plan-Sync: 1` from an ERP session = the ERP's own sync (stored, not sent back). See backend/API_CHANGES.md.
- Migration: backend/migrations/0090_tier_plan_sync.sql (tiers columns + plan_sync_outbox)
- Notes: Plans tab table gains Licence price and AMC columns and Edit / Delete next to the unchanged "Set price"; the edit
  dialog (ConsoleModal + ReasonField) has name, branch limit (Limited/Unlimited), licence price, AMC, Active. A plan whose change
  has not reached the ERP shows "Waiting to sync with the ERP" (sync_error as the tooltip). New env: ERP_SYNC_URL,
  ERP_SYNC_SECRET, ERP_SYNC_KIND (default gold-finance); empty URL/secret = sync off. Existing tiers default to 0 licence/AMC, synced.
- Ported to ERP: no
