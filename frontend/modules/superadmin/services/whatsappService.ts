/* WhatsApp through Meta for the console's kit screens (kit/components/WhatsApp*): Gold's own super admin calls the
 * backend's /superadmin/users/:id/whatsapp… routes directly. Answers stay in snake_case, as the kit's types expect, so
 * this does not go through the app's contract translator. */
import { API_BASE } from "@/common/services/httpClient";
import { readSuperAdminToken, readSuperAdminUser } from "@/modules/superadmin/services/superadminSession";
import type { WaBusiness, WaLogPage, WaPeriod, WaRates, WaTemplateInfo, WaUsageReport, WhatsAppAdapter } from "@/modules/superadmin/kit/types/whatsapp-types";

export const qs = (params: Record<string, string | number | undefined>) => {
	const q = new URLSearchParams();
	for (const [k, v] of Object.entries(params)) if (v !== undefined && v !== "") q.set(k, String(v));
	const s = q.toString();
	return s ? `?${s}` : "";
};

export const periodQs = (p: WaPeriod) => qs({ period: p.period, year: p.year, month: p.period === "month" ? p.month : undefined });

export async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
	const token = readSuperAdminToken();
	const user = readSuperAdminUser();
	let res: Response;
	try {
		res = await fetch(`${API_BASE}/superadmin/users/${user?.id ?? 0}${path}`, {
			method,
			headers: { "Content-Type": "application/json", ...(token ? { Authorization: `Bearer ${token}` } : {}) },
			body: body === undefined ? undefined : JSON.stringify(body),
		});
	} catch {
		throw new Error("Couldn't reach the server. Check your connection and try again.");
	}
	let json: { success?: boolean; data?: T; error?: string } | undefined;
	try {
		json = await res.json();
	} catch {
		/* non-JSON body */
	}
	if (!res.ok || json?.success === false) throw new Error(json?.error || res.statusText || "The action failed.");
	return json?.data as T;
}

export const whatsappAdapter: WhatsAppAdapter = {
	usage: (p) => call<WaUsageReport>("GET", `/whatsapp/usage${periodQs(p)}`),
	rates: () => call<WaRates>("GET", "/whatsapp/rates"),
	saveRates: (r, reason) => call<WaRates>("PUT", "/whatsapp/rates", { ...r, reason }),
	business: (id, p) => call<WaBusiness>("GET", `/businesses/${id}/whatsapp${periodQs(p)}`),
	saveBusiness: (id, input, reason) => call<WaBusiness>("PUT", `/businesses/${id}/whatsapp`, { ...input, reason }),
	messages: (id, f) => call<WaLogPage>("GET", `/businesses/${id}/whatsapp/messages${qs({ page: f.page, limit: f.limit, direction: f.direction, status: f.status, phone: f.phone })}`),
	templates: () => call<WaTemplateInfo[]>("GET", "/whatsapp/templates"),
	syncTemplates: () => call<WaTemplateInfo[]>("POST", "/whatsapp/templates/sync", {}),
	moveToMeta: (input, reason) => call<{ changed: number }>("POST", "/whatsapp/move-to-meta", { ...input, reason }),
	canManageProduct: true,
	canEditBusiness: true,
};
