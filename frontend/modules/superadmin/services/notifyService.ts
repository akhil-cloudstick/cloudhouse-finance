/* SMS, email and all-channel messaging for the console's kit screens (kit/components/Notify*): Gold's own super admin
 * calls the backend's /superadmin/users/:id/notify… routes directly, in snake_case as the kit's types expect. */
import { call, periodQs, qs } from "@/modules/superadmin/services/whatsappService";
import type { WaPeriod } from "@/modules/superadmin/kit/types/whatsapp-types";
import type { NotifyAdapter, NtAllReport, NtBusiness, NtLogPage, NtRates, NtReport, NtSmsTemplate, NtStatus } from "@/modules/superadmin/kit/types/notify-types";

const usageQs = (p: WaPeriod, channel: string) => qs({ period: p.period, year: p.year, month: p.period === "month" ? p.month : undefined, channel });

export const notifyAdapter: NotifyAdapter = {
	usage: (channel, p) => call<NtReport>("GET", `/notify/usage${usageQs(p, channel)}`),
	usageAll: (p) => call<NtAllReport>("GET", `/notify/usage${usageQs(p, "all")}`),
	rates: () => call<{ rates: NtRates; status: NtStatus }>("GET", "/notify/rates"),
	saveRate: (r, reason) => call<NtRates>("PUT", "/notify/rates", { ...r, reason }),
	smsTemplates: () => call<NtSmsTemplate[]>("GET", "/notify/sms-templates"),
	saveSmsTemplate: (event, t) => call<NtSmsTemplate[]>("PUT", `/notify/sms-templates/${encodeURIComponent(event)}`, t),
	business: (id, p) => call<NtBusiness>("GET", `/businesses/${id}/notify${periodQs(p)}`),
	saveAllowed: (id, allowed, reason) => call<NtBusiness>("PUT", `/businesses/${id}/notify`, { allowed, reason }),
	saveBusinessRate: (id, r, reason) => call<NtBusiness>("PUT", `/businesses/${id}/notify/rates`, { ...r, reason }),
	messages: (id, f) => call<NtLogPage>("GET", `/businesses/${id}/notify/messages${qs({ page: f.page, size: f.size, channel: f.channel, status: f.status, search: f.search })}`),
	canManageProduct: true,
	canEditBusiness: true,
};
