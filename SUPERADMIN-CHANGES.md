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

## 2026-12-11 — Branding: bigger Text size steps, new Text weight option; dropdown text no longer white on a white secondary colour
- By: Claude · Commit: develop (typography)
- Files: **kit** (kit/config/theme.ts, kit/common/appTheme.ts, kit/components/BrandingStep.tsx, kit/styles/branding-step.css — the ERP kit was edited first and copied here),
  frontend/common/config/theme.ts, frontend/modules/superadmin/config/theme.ts, frontend/modules/superadmin/components/BusinessWizard.tsx,
  frontend/common/providers/BrandingProvider.tsx, frontend/common/styles/app.css, frontend/common/components/ui/{Select,DatePicker,FileInput}.tsx
- API: `font_scale` accepts `large` too (compact 0.9 / default 1 / comfortable 1.12 / large 1.25); new `font_weight` (`regular` | `medium` | `bold`) on the branding request and response; an omitted `font_weight` keeps the stored value
- Migration: backend/migrations/0092_tenant_font_weight.sql (add-only)
- Notes: the ERP kit already has the same files; the ERP gold BusinessWizard still needs the fontWeight state/payload (same as superadmin BusinessWizard). POS kit copy not updated yet.
- Ported to ERP: yes

## 2026-12-11 — New "Fixed-Amount Gold Schemes" module grant; Branding font size now scales the whole app; login panels get a matching border
- By: Claude · Commit: develop (see git log, "fixed-amount schemes")
- Files: backend/common/models/tenant_branding.go, frontend/modules/superadmin/utils/dashboardHelpers.ts,
  frontend/modules/superadmin/components/BusinessWizard.tsx (MODULE_HINTS), frontend/common/styles/app.css, frontend/common/styles/login.css (no kit change)
- API: new module key `fixed_amount_scheme` in `KnownModules` (`/superadmin/catalogue`, `SetModules`); schemes gain `eligibility_method`
  (`ltv` | `fixed_amount`), `fixed_rate_per_gram`, `additional_charges[]`; loans gain `scheme_eligibility_method`,
  `scheme_fixed_rate_per_gram`, `additional_charges_applied[]`. See backend/API_CHANGES.md.
- Migration: backend/migrations/0091_fixed_amount_schemes.sql (add-only)
- Notes: the ERP Gold Finance console already has the label and hint (ERP commit "label and hint for the fixed_amount_scheme module grant").
  Font size (`fontScale`) was always saved correctly; it only scaled body text. Plain px font sizes in app.css now read `--brand-font-scale`.
- Ported to ERP: yes

## 2026-12-09 — Optional username/password popup before the superadmin pages open
- By: akhil · Commit: 9c5e901b (akhil_dev)
- Files: backend/modules/WebApp/controllers/web_static.go, backend/modules/WebApp/controllers/web_static_test.go,
  backend/common/routers/routes.go, backend/config/env.go, backend/.env.example, docker-compose.yml (no kit change)
- API: none. `/api` and `/uploads` on the superadmin address never ask for it, so the ERP console and the apps are unaffected.
- Migration: none
- Notes: Server setting, not a console screen change. New env SUPERADMIN_GATE_USER and SUPERADMIN_GATE_PASSWORD put an
  HTTP Basic Auth popup (like .htaccess) in front of the superadmin.<BASE_DOMAIN> pages only; either empty = off (the
  default), so existing deployments look and work as before. Business addresses never see it. If the ERP serves its own
  console pages, it can add the same gate on its side.
- Ported to ERP: no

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
