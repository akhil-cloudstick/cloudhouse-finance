# SMS notifications: status and server steps (Gold Finance + POS)

Last updated 2026-12-19. The same file is in `gold-app/` (Gold Finance) and `pos-backend/` (POS).
The full design is in `NOTIFICATIONS-PLAN.md`. This file says where things stand and what to run on the server.

Email is on hold (MSG91 email plan not renewed), so this file covers SMS only. Email stays off by itself while `MSG91_SMTP_USER` / `MSG91_SMTP_PASS` are empty.

## 1. Where it stands

| Part | State |
|---|---|
| Code: backend, web, super admin, owner phone app (Gold and POS) | Done, pushed to `develop` |
| Database changes | Applied automatically when the backend starts |
| Login OTP by SMS | Working. Uses the existing MSG91 template "Service-Login" (already approved). Tested to 9048300196 on 2026-12-17 |
| Payment, reminders, loan update, documents, admin alert (Gold) and bill, admin alert (POS) | Templates created in MSG91 on 2026-12-17, waiting for MSG91 approval. Until each is linked (section 4) that message keeps going by WhatsApp |
| POS offers and coupons by SMS | Not possible on sender CLODHS: MSG91 auto-rejects them as promotional. They stay on WhatsApp |
| Email | On hold |

Defaults applied by the first start:
- A business that already sends WhatsApp keeps WhatsApp only.
- Every other business, and every new one, starts on SMS only.
- Super admin can change this per business: Businesses → open the business → "SMS & email" tab (POS) / Notifications card (Gold).

## 2. Server setup (once per server)

### Gold Finance (docker-compose)
In the `.env` file next to `docker-compose.yml`, add:

```
MSG91_AUTHKEY=<paste from MSG91: Settings → Security → AuthKey>
NOTIFY_SEND=on
```

Everything else (sender CLODHS, link domain cloudhousefinance.com) is already set in `docker-compose.yml`. Then:

```
git pull origin develop
docker compose up -d --build cloudhousewild_backend cloudhousewild_frontend
docker compose logs -f cloudhousewild_backend | grep notify
```

(If you deploy with `./deploy.sh` instead, run it as usual. Docker Compose reads the `.env` next to `docker-compose.yml` by itself.)

### POS backend
In `pos-backend/.env` add:

```
MSG91_AUTHKEY=<same key>
MSG91_SMS_SENDER=CLODHS
NOTIFY_SEND=on
```

Then pull `develop`, rebuild and restart the backend the usual way.

### Check it started right
The backend log must show:

```
notify: SMS ready true, email ready false, sending true
```

- `SMS ready false`: the AuthKey is missing.
- `sending false`: `NOTIFY_SEND` is not `on`. In that case messages are only saved, never sent.

Never commit the key. It only goes in the server's `.env`.

## 3. MSG91 templates (account cloudhouse2, sender CLODHS)

| Product | Message (event) | MSG91 template name | MSG91 template ID | State on 2026-12-17 |
|---|---|---|---|---|
| Both | Login / sign-in code (`otp`) | Service-Login | 68777d4fd6fc0532a9310ef2 | Approved, already linked in code |
| Gold | Payment received (`payment_received`) | ch-gold-payment-received | 6b23d34ac7219627cc022f82 | Pending |
| Gold | Due reminder (`due_reminder`) | ch-gold-due-reminder | 6b23d36a21b309980f0f2b32 | Pending |
| Gold | Overdue (`overdue_reminder`) | ch-gold-overdue | 6b23d38990daea8aa20a33a2 | Pending |
| Gold | Loan update (`loan_update`) | ch-gold-loan-update | 6b23d3f7804a109c330adfb2 | Pending |
| Gold | Document ready (`document_ready`) | ch-gold-document-ready | 6b23d414b299e7678005f542 | Pending |
| Both | Admin alert (`admin_alert`) | ch-admin-alert | 6b23d430179f9330500cadc4 | Pending |
| POS | Bill (`bill`) | ch-pos-bill | 6b23d44f39473f9da40bc623 | Pending |
| POS | Offer / coupon | ch-pos-offer, ch-pos-special-offer | — | Rejected (promotional), not used |

The wording in MSG91 and in the code is the same, so nothing else needs changing.

## 4. When MSG91 approves a template (no code change, no restart)

1. MSG91 → SMS → Templates: the template shows **Verified by DLT**.
2. Open super admin → **Messaging** → **SMS templates**.
3. Find the message (e.g. "Payment received"), paste its MSG91 template ID from the table above, and Save. Its chip changes from "No template id" to "Ready".
4. From then on that message goes by SMS for every business that has SMS on for it.

Do it on the Gold super admin for the Gold rows and on the POS super admin for the POS rows. Admin alert goes in both.

Do not paste an ID while it is still Pending or Rejected. MSG91 refuses to send on it, so those messages would fail instead of going by WhatsApp.

## 5. Test after linking

- Send a real action to a test customer with phone 9048300196, for example a payment on a Gold test loan or a POS bill.
- Check three places:
  - MSG91 → SMS → Logs: shows Delivered.
  - Super admin → Messaging → SMS: the business's count goes up.
  - The business's Settings → Notifications log: the message is listed. A failed one has a Retry button.

## 6. Usage and invoicing

- Super admin → Messaging → SMS shows each business's SMS for the month, counted in SMS parts. One part is 160 English characters, or 70 for Malayalam and other Unicode.
- Set the prices once under "SMS and email rates": free SMS per month, price per SMS, and our MSG91 cost per SMS. A business can have its own price.

## 7. Known items

- POS backend test `TestValidShopOptionsTypeSections/textile_with_stitching` fails. It is in the shop-options code (other work), not in SMS.
- On start, the log shows "wameta: creating template ...: Application does not have permission". This comes from the existing Meta WhatsApp setup (the Meta app's permissions), not from SMS. WhatsApp sending on existing templates is not affected.
- Email: when the plan is renewed, add the domains notify.cloudhousefinance.com / notify.cloudhousepos.com in MSG91, add the DNS records MSG91 shows, then set `MSG91_SMTP_USER` and `MSG91_SMTP_PASS` in `.env`. See `NOTIFICATIONS-PLAN.md`.
