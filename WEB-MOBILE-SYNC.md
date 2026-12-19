# Web ⇄ mobile changes still to carry over

A product's web/desktop app and its phone apps are the same product: a page, section, field, action or rule added
or changed on one side must reach the other (see `CLAUDE.md`, "Web and mobile stay in step"). Whoever makes a
change that the other side does not have yet adds an entry here **in the same commit**, newest first. Whoever
builds it on the other side flips `Done on the other side` to `yes` (with their commit).

Entry format:

```
## YYYY-MM-DD — <one line: what changed, as the user sees it>
- By: <name> · Commit: <short hash or branch>
- Made in: <web/desktop admin | web/desktop staff | mobile owner app | mobile staff app | …>
- Needed in: <the matching app(s) on the other side>
- Files: <paths>
- API: <endpoints / fields it uses, or "none">
- Done on the other side: no
```

---

<!-- New entries go below this line, newest first. -->

## 2026-12-17 — Settings › Notifications (channels per message type, usage, SMS / email log) and customer email
- By: Claude · Commit: akhil_dev
- Made in: web/desktop admin and mobile owner/staff app (both built together)
- Needed in: nothing; built on both sides
- Files: frontend/modules/settings/{components/NotificationsPanel,services/notificationsService,types/notifications-types}.tsx/ts, frontend/modules/integrations/components/SettingsModalContent.tsx, customer register/edit modals; mobile/admin/src/modules/integrations/{components/NotificationsPanel,services/notificationsService,types/notifications-types}, SettingsSheet.tsx, CustomerFormSheet.tsx
- API: `GET|PUT /users/:user_id/notifications` (PUT `{enabled: {group: [channels]}}`), `GET /users/:user_id/notifications/log?page=&size=&channel=&status=`, `POST /users/:user_id/notifications/log/:id/retry`; customer `email` (optional); permission Notification_Settings (view / update)
- Done on the other side: yes

## 2026-12-11 — Fixed-Amount schemes, named extra charges on schemes, and a loan that no longer needs today's gold rate
- By: Claude · Commit: develop (fixed-amount schemes)
- Made in: web/desktop admin (Schemes form, New Loan page, super admin module list)
- Needed in: mobile owner/staff app: the scheme create/edit screen (Scheme Type when the `fixed_amount_scheme` module is on, Fixed Rate per gram, Additional charges), the New Loan / CreateLoanSheet eligible amount and payout (fixed rate x net weight; extra charges withheld or added), and the apiContract key maps
- Files: frontend/modules/schemes/components/SchemeModalContent.tsx, frontend/modules/loans/pages/NewLoanPage.tsx, frontend/common/services/apiContract.ts
- API: scheme `eligibility_method`, `fixed_rate_per_gram`, `additional_charges[]`; loan `scheme_eligibility_method`, `scheme_fixed_rate_per_gram`, `additional_charges_applied[]`; creating a loan no longer fails when the latest gold rate is older than today
- Done on the other side: no
