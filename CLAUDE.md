# gold-app — rules for everyone working in this repo

Read this before changing anything. These rules hold for every task, with or without being asked.
Next.js rules for the web app: `frontend/CLAUDE.md` (→ `frontend/AGENTS.md`).

## 1. The super admin is a copy of the ERP console — keep them the same

Gold Finance's own super admin (`frontend/modules/superadmin/`, API in `backend/modules/SuperAdmin/`) is the same
screen as the **Gold Finance product page in the CloudHouse ERP** (the ERP's `software-console/gold`). The ERP is the
**main one**. The ERP is not in this repo and you may not have it, so:

- **Every super admin change is logged** in [`SUPERADMIN-CHANGES.md`](SUPERADMIN-CHANGES.md), in the same commit
  as the change: a new field, option, step, button, validation, endpoint, response field or migration. The lead
  ports each entry into the ERP. A change that is not logged is lost the next time the ERP copy is synced back here.
- **The kit is never edited here alone.** `frontend/modules/superadmin/kit/` is byte-identical to the ERP's master
  copy (rules in `frontend/modules/superadmin/kit/README.md`: relative imports only, no data calls, `sa-` CSS
  only). If a kit file truly has to change, change it, log it with **kit** in the entry, and say so in the PR —
  the lead makes the same change in the ERP and copies it to every product.
- **Don't change the layout.** The super admin looks the same in every product (Gold, POS, ERP): same pages,
  same wizard steps, same modal, same table. Add **options** (a field, a switch, a section inside an existing
  step) with the kit's parts — `WizardFrame`, `BrandingStep`, `sa-modal`, `sa-field`, `sa-grid-2`, `sa-check`,
  `Seg`, `Select`, `ReviewRow`. Never a new layout, new spacing or new styles for the same thing.
- A super admin API change must stay backward compatible (new fields optional, old ones kept) — the ERP calls the
  same API and may run an older console for a while.

## 2. Web and mobile stay in step

The web app (and its desktop build) and the phone apps are one product:

| Web / desktop | Phone app |
|---|---|
| `frontend/` admin and staff pages | `mobile/admin/` |
| `frontend/` customer pages | `mobile/customer/` |

- A page, section, field, action or rule **added or changed on one side must be made on the other side too** —
  in the same change when you can.
- If the other side is not done in the same commit, log it in [`WEB-MOBILE-SYNC.md`](WEB-MOBILE-SYNC.md)
  (`Done on the other side: no`) in that commit. When you build a pending entry, flip it to `yes`.
- Both sides use the same API (`backend/`); an API change made for one side keeps the other side working.
- Before starting work in either app, read the open entries in `WEB-MOBILE-SYNC.md`.

## 3. Before calling a change done

- Admin, staff or customer page added or changed → done in the matching phone app too, or logged in
  `WEB-MOBILE-SYNC.md`.

Super admin changes, also:

- The entry is in `SUPERADMIN-CHANGES.md` and the build passes (`frontend`: type-check; `backend`: `go build ./...`).
- Nothing in `frontend/modules/superadmin/kit/` changed without a **kit** entry.
- New fields have a default that keeps existing businesses looking and working as they did.
