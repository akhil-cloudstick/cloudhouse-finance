# Plan: WhatsApp + SMS + Email notifications for Gold Finance and POS (MSG91)

## Context
Gold Finance and POS only reach customers by WhatsApp today (Meta Cloud API, staged and not yet committed in both repos). POS can also email bills, but only through each shop's own SMTP account. Some businesses want SMS, some want email, and some want two or three channels at once. Business admins also want the same updates as alerts. Customers get links to documents and bills, and those links must be safe: a link opens one read-only page and nothing else on the server.

Goal: super admin picks the channels allowed for each business and each message type. The business admin picks from those (all of them or some; if only one is allowed, that's the only one). Messages and email templates are clean and premium, with no images. Every customer message carries the **business's** name, never CloudHouse.

MSG91 account as found (2026-12-17, read-only check):
- SMS: sender IDs CLODHS / CLOUDHOUSE / CLOUDHOUSEINT exist; DLT-verified templates signed "- CLOUD HOUSE"; the newer melusiv templates failed DLT.
- Email: **plan expired** (renewal needed). Verified domains include erp.cloudhousetechnologies.com. No cloudhousefinance / cloudhousepos domain yet.

## Decisions (from the user)
- Super admin sets the **allowed** channels per business × message type. The business admin turns on any of the allowed ones. If only one is allowed, they can't choose another.
- SMS goes out under the shared CloudHouse sender ID (CLODHS). The text always starts with the business name. A business's own sender ID is a later add-on, because it needs that business's own DLT registration.
- Email: one verified sending domain per product, **notify.cloudhousefinance.com** and **notify.cloudhousepos.com**. Each business gets its own address and display name: `"Sree Gold Loans" <sree@notify.cloudhousefinance.com>`, with reply-to set to the business's support email. A separate subdomain per business (sree.cloudhousefinance.com) was rejected: every business would need its own DNS records and MSG91 verification, and mail from a new subdomain starts with no reputation. It can be added later for a business that asks.
- Links: opaque, random, expiring, cancellable, rate-limited. Each one serves one read-only page only (details below). The link is on the **business's own subdomain** through the existing wildcard DNS and deploy, e.g. `https://sree.cloudhousefinance.com/l/Xk92pQ7m` or `https://freshmart.cloudhousepos.com/l/Qm4tZ81a`, so even the link shows the business. The token decides the business, and a token used on another business's subdomain gets the expired page.
- Email needs only the verified domain, no mailbox. The wildcard DNS doesn't cover email: SPF/DKIM/DMARC records are added once for each notify domain (2 in total).
- Work goes ahead before the MSG91 email renewal. Only the live email test waits for it.
- Test recipients: phone 9048300196, email akhil@cloudstick.io.
- Secrets: the user pastes `MSG91_AUTHKEY` / SMTP password into `.env`. I prepare the empty lines and fill every non-secret value.
- DLT, done by me in the browser: the user only signs in to the DLT portal in Chrome (password/OTP). I then fill in every template, pick header CLODHS, and show the list once before submitting.
- Secrets can't be copied by me (fixed rule, even with permission). To keep it at ~20 seconds for the user, I open the MSG91 AuthKey page in Chrome and the `.env` file in the editor with the empty lines ready. The build and tests don't wait for it; it's needed only for the final live send.
- Defaults, set once by the migration and changeable later by super admin:
  - A business that **already sends WhatsApp** today (Gold: a WhatsApp/Meta message sent or a QR session linked; POS: `allow_whatsapp` on with WhatsApp connected) stays on **WhatsApp only**. No SMS is added and nothing changes for its customers.
  - Every **new** business, and every existing one not using WhatsApp, starts on **SMS only**. WhatsApp and Email are off.
  - New businesses created later start on SMS only. The default is applied where the business is created (Gold tenant create, POS client create).

## Design

### 1. Shared notify core: `backend/common/notify/` (same files in Gold and POS, like `common/wameta`)
- `channels.go`: the channels `whatsapp | sms | email` and the message **groups**: `receipt`, `reminder`, `update`, `document`, `offer`, `otp`, `admin_alert`. Each product maps its events to a group.
- `msg91_sms.go`: MSG91 Flow API `POST https://control.msg91.com/api/v5/flow` (header `authkey`), body `{template_id, short_url:0, recipients:[{mobiles, biz, name, ...}]}`. Each event has one DLT template id, and the business name is always the `##biz##` variable.
- `mailer.go`: MSG91 SMTP (`smtp.mailer91.com:587`, STARTTLS). Reuses POS's `common/messaging/mailer.go` sender (plain + HTML multipart), so our own templates are rendered here rather than in MSG91's editor.
- `templates/email/*.html` (Go `html/template`): one premium layout with no images. The business name is the header text, the accent colour comes from the business's branding, there is a clean details table, one action button for the link, and a footer with the business's address and phone. No CloudHouse text. Plain-text version too.
- `dispatch.go`: `Send(ctx, Notice{BusinessID, ShopID, Event, To{Name, Phone, Email}, Vars, Text, Link})`.
  - Works out the channels from the settings (allowed ∩ enabled).
  - Writes one row per channel to `notify_messages`: status, attempts, retries with backoff, never inline. Same claim/`SKIP LOCKED` worker pattern as `wameta/service.go`.
  - The WhatsApp row goes to the existing sender (`config.WhatsApp.Send` with the event on ctx, so Meta/QR routing is unchanged).
  - A missing phone or email skips that channel with a logged reason, and never blocks the other channels.
- `settings.go` + migration: `notify_channel_settings(business_id, grp, allowed text[], enabled text[])`. `enabled` is always clamped to `allowed` on save and on read.
- `usage.go`: monthly count per business per channel, for the super admin usage view and the manual invoicing already agreed for WhatsApp.
- `links.go`: secure links (section 4).

### 2. Gold Finance (`gold-app`, branch akhil_dev, build on the staged WA work)
- `modules/Loan/controllers/loan.go` `notifyCustomer` → `notify.Send` (keeps the communication log and in-app notification). The same switch applies at the other direct `config.WhatsApp.Send` call sites: `billing.go`, `customer_auth.go` (OTP), `indemnity_bond.go` (e-sign), `reminder.go`. The existing `goldEventForTitle` mapping in `common/controllers/wa_meta.go` becomes the event→group map.
- `CommunicationLog.Channel` gets `SMS` and `Email` values beside `WhatsApp`.
- Customer **email** (Gold has none today): add an optional `email` column + field in the customer form, on web and mobile (parity rule).
- Documents by link: receipts, statements and pledge slips render from the existing `backend/templates/*.html` on the public link page.
- Admin alerts: new loan application, payment received, release, auction events. They go to the business's admin employees (`Employee.Email` / phone) on the channels enabled for the `admin_alert` group. Their link is a **login-only app link** (`/loans/:id`), never a public token.

### 3. POS (`pos-backend`, branch akhil_branch)
- Same `common/notify` copy. Bills (`Bills/service/sender.go` `BillSender` → `notify` channels; `auto_email.go` and `auto_whatsapp.go` route through the dispatcher), offers/coupons (`Customers/controllers/promo_send.go`), OTP (`Customers/controllers/otp.go`), low-stock (`LowStockAlerts/alerts.go`) as admin alerts.
- The existing `clients.allow_whatsapp / allow_email` flags become the "allowed" set for the `receipt` group (migrated into `notify_channel_settings`; old columns kept and still read, so nothing breaks).
- A shop's own SMTP stays as an option: if a shop saved its own SMTP, email goes from it, otherwise from MSG91.

### 4. Secure links (both products)
- The token is 32 random bytes (base64url) stored in `notify_links(token_hash, business_id, kind, record_id, expires_at, revoked_at, views, last_view_at)`. Only the **SHA-256 hash** is stored. The token carries no ids, so editing or guessing it reveals nothing.
- Expiry: bills/receipts 90 days, loan documents 30 days, offers until the offer ends. Super admin/business can cancel a link.
- The public route `GET /l/:token` is the only public route:
  - It renders one read-only HTML page (the bill or document, with Download PDF / Print).
  - There are no API calls from the page and no other data. Invalid, expired and cancelled tokens all get the same "link expired" page (no information leaks).
  - Rate limit per IP (e.g. 30/min) plus a lockout after repeated bad tokens.
  - Headers: `Cache-Control: no-store`, `X-Robots-Tag: noindex`, strict `Content-Security-Policy` (no scripts except print), `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`.
  - Each view is logged (count, time).
- The POS link page (`Messaging/controllers/link_page.go`) and `wameta/links.go` move to the stored tokens. Old signed tokens are still accepted until they reach 90 days, so links already sent keep working.

### 4b. Usage and billing for SMS and Email (same as WhatsApp)
Reuse the WhatsApp usage model (`common/wameta/usage.go`: `Usage`, `BusinessUsage`, `pricingFor`, `month`, `UsageReport`, `BusinessReport`, `FreeLeft`) for SMS and Email in `common/notify/usage.go`. The fields and logic are the same, so the screens can share components.
- Counted from `notify_messages` per business × channel × month:
  - sent, failed, billable;
  - free allowance used;
  - to invoice;
  - **our MSG91 cost**;
  - **amount to invoice**;
  - platform messages (our own messages to the business, never invoiced).
- SMS is counted in **parts** (MSG91 bills one credit per 160 characters, or per 70 for Unicode such as Malayalam). Email is counted per email.
- Rates are set in super admin, with a product default and a per-business override:
  - free SMS per month and free emails per month;
  - price per SMS part and per email;
  - our cost per SMS part and per email, used for the "We paid MSG91" figure.

  They're stored in `notify_rates` and `notify_business_rates`, like `wa_business_settings`.
- Gives per-business totals, by message type, and the 12 months of the year.
- **Super admin**, using the existing `WhatsAppUsage.tsx` kit:
  - The Usage page gets a channel switch, **WhatsApp | SMS | Email | All**.
  - Each channel has the same period picker (`WaPeriodPicker`), the same stat tiles (Sent · Free given · To invoice · We paid MSG91 · To invoice ₹) and the same business table that opens the business.
  - "All" adds up the three channels per business for one invoice figure.
  - The business detail Notifications card shows that business's usage per channel this month, by type, and by month.
- **Business side** (customer view, like `integrations/MetaWhatsAppPanel.tsx`): Settings → Notifications shows this month's sent count per channel, the free allowance left, the amount so far, and a message log (channel, recipient, type, status, time). Web and mobile. Read-only, gated by the same new permission.
- Endpoints, mirroring the WhatsApp ones:
  - `GET /superadmin/notify/usage?channel=&month=&year=`
  - `GET /superadmin/businesses/:id/notify/usage`
  - `GET/PUT /superadmin/notify/rates`
  - `PUT /superadmin/businesses/:id/notify/rates`
  - `GET /notify/overview`
  - `GET /notify/log` (business side)

### 5. Screens
- **Super admin** (Gold `frontend/modules/superadmin`, POS `pos-application/src/modules/superadmin`, kept identical; same change in the ERP software console if it shows that business page, per the super-admin sync rule):
  - On the business detail page, a **Notifications** card: a grid of message groups × WhatsApp/SMS/Email toggles (allowed), plus usage per channel this month.
  - A product-level **SMS templates** list: event → MSG91 template id (not a secret, editable).
- **Business admin** Settings → **Notifications** (web + mobile apps, dark + light, shared layout):
  - The same grid, showing only the allowed channels. Toggles turn them on or off, and a group with one allowed channel shows it fixed.
  - Gated by a new permission `notification_settings_manage` (front + back).
- Labels only, no helper text (UI rule).

### 6a. What customers actually see (after it's built)
These are real examples with sample businesses **Sree Gold Loans** (Gold) and **Fresh Mart** (POS). No message ever says CloudHouse.

**SMS — Gold (Sree Gold Loans)**
```
From: JD-CLODHS-S
Payment of Rs 4,250 received for loan SG-1042 on 17-12-2026. Thank you. - Sree Gold Loans
```
```
From: JD-CLODHS-S
Dear Ravi, interest of Rs 4,250 for loan SG-1042 is due on 20-12-2026. Please pay on time. - Sree Gold Loans
```
```
From: JD-CLODHS-S
Dear Ravi, loan SG-1042 is overdue since 01-12-2026. Please visit the branch or pay at the earliest. - Sree Gold Loans
```
```
From: JD-CLODHS-S
Dear Ravi, update on loan SG-1042: Release approved. - Sree Gold Loans
```
```
From: JD-CLODHS-S
Dear Ravi, your Loan Statement for loan SG-1042 is ready. View: https://sree.cloudhousefinance.com/l/Xk92pQ7m - Sree Gold Loans
```
```
From: JD-CLODHS-S
482913 is your Sree Gold Loans login code. Valid 10 minutes. Do not share it.
```

**SMS — POS (Fresh Mart)**
```
From: JD-CLODHS-S
Thank you for shopping. Bill FM-2291 of Rs 1,348. View: https://freshmart.cloudhousepos.com/l/Qm4tZ81a - Fresh Mart
```
```
From: JD-CLODHS-S
Flat 20% off on fruits this weekend. Valid till 22-12-2026. Details: https://freshmart.cloudhousepos.com/l/Ha7Kd02p - Fresh Mart
```

**SMS — admin alert (to the business's own staff)**
```
From: JD-CLODHS-S
Alert: Payment received - Rs 4,250 on SG-1042 by Ravi. Open the app to view. - Sree Gold Loans
```

**WhatsApp (Gold, payment received)**: the business name is the bold header line.
```
Sree Gold Loans
Dear Ravi, we have received your payment for gold loan SG-1042.

Amount Rs 4,250 received on 17 Dec 2026.

Thank you. Please keep this message for your records.
[ Got it ]
```

**Email (Gold, payment received)**
```
From:     Sree Gold Loans <sree@notify.cloudhousefinance.com>
Reply-To: support@sreegold.in
Subject:  Payment received for loan SG-1042

┌──────────────────────────────────────────┐
│ SREE GOLD LOANS                          │  ← business name in its brand colour, no logo image
├──────────────────────────────────────────┤
│ Payment received                         │
│ Dear Ravi, thank you. We have received   │
│ your payment.                            │
│                                          │
│ Loan number      SG-1042                 │
│ Amount           Rs 4,250.00             │
│ Paid on          17 Dec 2026, 11:42 AM   │
│ Mode             UPI                     │
│                                          │
│        [ View receipt ]                  │  ← secure link
├──────────────────────────────────────────┤
│ Sree Gold Loans · MG Road, Kochi         │
│ +91 98470 12345 · support@sreegold.in    │
└──────────────────────────────────────────┘
```

**Email (POS, bill)**
```
From:    Fresh Mart <freshmart@notify.cloudhousepos.com>
Subject: Your bill FM-2291 from Fresh Mart
Header "FRESH MART" → "Thank you for shopping" → item table (item, qty, amount) → total Rs 1,348 → [ View / download bill ] → footer with the shop's address and phone.
```

Wording and look can be changed freely before DLT submission. Once the SMS texts are approved on DLT, any change needs a fresh approval.

### 6. SMS format (shared sender ID, registered on DLT under the Cloud House entity, then added in MSG91)
How a customer sees it: the message text never says CloudHouse. It is signed with the business's name. The only CloudHouse trace is the sender line at the top (CLODHS, with the operator prefix and type suffix added by the network). That line can only show the business's own name with its own sender ID (below).
The old templates' "- CLOUD HOUSE" signature is not a DLT requirement, so the new templates leave it out. If an operator rejects a template because the signature is a variable, we resubmit with the business name as the first word instead (`##biz##: Payment of …`); it still never shows CloudHouse.

```
From: JD-CLODHS-S
Payment of Rs 4,250 received for loan SG-1042 on 17-12-2026. Thank you. - Sree Gold Loans
```

Each template is registered once on DLT with variables, and every business uses it (`##biz##` = business name):

| Product | Event | DLT template text (MSG91 variables) |
|---|---|---|
| Gold | Payment received | `Payment of Rs ##amount## received for loan ##loan## on ##date##. Thank you. - ##biz##` |
| Gold | Due reminder | `Dear ##name##, interest of Rs ##amount## for loan ##loan## is due on ##date##. Please pay on time. - ##biz##` |
| Gold | Overdue | `Dear ##name##, loan ##loan## is overdue since ##date##. Please visit the branch or pay at the earliest. - ##biz##` |
| Gold | Loan update | `Dear ##name##, update on loan ##loan##: ##status##. - ##biz##` |
| Gold | Document ready | `Dear ##name##, your ##doc## for loan ##loan## is ready. View: ##link## - ##biz##` |
| Both | OTP | `##otp## is your ##biz## login code. Valid 10 minutes. Do not share it.` |
| POS | Bill | `Thank you for shopping. Bill ##bill## of Rs ##amount##. View: ##link## - ##biz##` |
| POS | Offer | `##offer## Valid till ##date##. Details: ##link## - ##biz##` |
| Both | Admin alert | `Alert: ##event## - ##detail##. Open the app to view. - ##biz##` |

DLT limits each variable to 30 characters, so long text (a business name over 30 characters, a long status) is cut cleanly at a word boundary. Links use our own short link (`https://<link base>/l/<token>`).

**Own sender ID (later add-on, per business):** the business registers on DLT itself (its own entity id and header, e.g. SREEGL). Then even the sender line shows its name:
```
From: JD-SREEGL-S
Payment of Rs 4,250 received for loan SG-1042 on 17-12-2026. Thank you. - Sree Gold Loans
```
That needs its own templates approved on its DLT. Super admin would hold its sender ID, entity id and template ids, and the dispatcher uses them when they are set. It is not built in phase one; the data fields are reserved.

## What only the user does (credentials, payments, DNS, DLT)
- Renew the MSG91 Email plan (purchase).
- DNS: add the records MSG91 shows for notify.cloudhousefinance.com and notify.cloudhousepos.com (requires owning both domains).
- DLT portal: submit the SMS templates (I give the exact texts); MSG91 then shows them as "Verified by DLT".
- Paste the secrets into each backend's `.env`: `MSG91_AUTHKEY`, `MSG91_SMTP_USER`, `MSG91_SMTP_PASS`. Plus the non-secret values I'll list: `MSG91_SMS_SENDER=CLODHS`, `MAIL_FROM_DOMAIN`, `NOTIFY_LINK_BASE`, `NOTIFY_SEND=off|on`.

## What I do in MSG91 (browser, asking before each submit)
- Add both email domains and read out their DNS records.
- Create the SMS templates in MSG91 with the DLT ids.
- Create the SMTP credential (you copy the password into `.env` yourself).
- Send test SMS and email to your own number and address, then check the MSG91 logs.

## Build order: one continuous run, no stops between steps (user's choice; client needs it today)
Don't stop midway or ask between steps. Submit the DLT templates as early as possible, because SMS go-live waits on DLT approval and email waits on the renewal + DNS. WhatsApp is live as soon as the code is in.
Everything is built start to finish in one go, with no pause for approval between steps. A live progress artifact tracks each sub-task. Current code is re-audited before touching it, changes are additive only, and there is one full regression pass at the end.
1. `common/notify` core + migrations + secure links, in Gold. Unit tests (settings clamp, dispatcher fan-out, token hash/expiry/rate limit).
2. Gold wiring (notifyCustomer and direct sends, customer email, admin alerts, document link page, email templates).
3. Gold screens: super admin card + SMS template list + business settings on web and mobile + permission.
4. POS: core copy (`diff -r` clean against Gold), bills/offers/OTP/low-stock wiring, allow-flag migration, screens.
5. MSG91 setup in the browser (domains, SMTP connection, DNS records listed for you). Prepare the DLT template texts and fill them in once you're logged in to the DLT portal. Fill the `.env` values that aren't secret.
6. Build + tests in all repos, regression pass, stage the real changes only. Then ask you to restart the backend, send the live tests to 9048300196 / akhil@cloudstick.io, and run the link security checks.
Only steps that need you wait: the DLT login, the email renewal, DNS, pasting the key, and the backend restart. Everything else continues around them.
- Logs to update: `SUPERADMIN-CHANGES.md`, `API_CHANGES.md`, `WEB-MOBILE-SYNC.md` in both repos.

## Verification
- `go build ./... && go test ./...` in both backends. Frontend type-check/build in gold-app/frontend, pos-application, and both mobile apps.
- Defaults after migration: a business that uses WhatsApp shows WhatsApp only, and a business that doesn't, plus a newly created one, shows SMS only.
- With `NOTIFY_SEND=off`, existing flows behave exactly as now (WhatsApp only). Check the communication log and delivery rows.
- You restart the backend. Then:
  - Super admin allows WhatsApp+SMS+Email for a test business.
  - The business admin enables two of them.
  - A test payment/bill sends exactly those two (MSG91 SMS log + email log + the `notify_messages` rows).
  - The email shows the business name in the sender, header and footer, and renders cleanly in Gmail light/dark.
- Link checks:
  - a tampered token, an expired token and a cancelled token all show the same expired page;
  - 40 rapid requests get rate-limited;
  - the response headers are set;
  - the page makes no API calls (network tab via Chrome).
- Admin alert: the link opens the app only after login.
- Usage:
  - after the test sends, super admin Usage → SMS and → Email show the test business with the right sent, free, to-invoice and amount, matching the MSG91 logs;
  - a long or Malayalam SMS counts its parts;
  - the business's own Settings → Notifications shows the same month figures and the log.

## MSG91 SMS templates (created 2026-12-17, sender CLODHS)
Each template is linked in code (EventDef.TemplateID) only once MSG91 shows it as "Verified by DLT". Until then, that event doesn't go by SMS.

| Event | MSG91 template | MSG91 template ID | Status |
|---|---|---|---|
| OTP (both) | Service-Login (existing) | 68777d4fd6fc0532a9310ef2 | Verified by DLT, linked |
| Gold payment_received | ch-gold-payment-received | 6b23d34ac7219627cc022f82 | Pending |
| Gold due_reminder | ch-gold-due-reminder | 6b23d36a21b309980f0f2b32 | Pending |
| Gold overdue_reminder | ch-gold-overdue | 6b23d38990daea8aa20a33a2 | Pending |
| Gold loan_update | ch-gold-loan-update | 6b23d3f7804a109c330adfb2 | Pending |
| Gold document_ready | ch-gold-document-ready | 6b23d414b299e7678005f542 | Pending |
| Admin alert (both) | ch-admin-alert | 6b23d430179f9330500cadc4 | Pending |
| POS bill | ch-pos-bill | 6b23d44f39473f9da40bc623 | Pending |
| POS offer / coupon | — | — | Promotional: CLODHS is a service sender, so MSG91 auto-rejects it. Offers stay on WhatsApp. |
