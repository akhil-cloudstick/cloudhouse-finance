import { apiRawFetch } from "@/common/services/httpClient";
import { employeeId } from "@/common/offline/session";
import type { MetaLogPage, MetaWhatsApp } from "@/modules/integrations/types/meta-whatsapp-types";

/* WhatsApp through Meta for Settings › WhatsApp. These routes were written against the current contract
 * (/users/:user_id/integrations/whatsapp/meta…), so the path is built here and answers stay in snake_case. */

const base = () => `/users/${employeeId() ?? 0}/integrations/whatsapp/meta`;

async function call<T>(method: string, path: string): Promise<T> {
	const res = await apiRawFetch(`${base()}${path}`, { method, headers: { "Content-Type": "application/json" } });
	let json: { success?: boolean; data?: T; error?: string } | undefined;
	try {
		json = await res.json();
	} catch {
		/* non-JSON body */
	}
	if (!res.ok || json?.success === false) throw new Error(json?.error || "The request failed, please try again.");
	return json?.data as T;
}

export const getMetaWhatsApp = () => call<MetaWhatsApp>("GET", "");
export const listMetaMessages = (page: number, direction: string) =>
	call<MetaLogPage>("GET", `/messages?page=${page}&limit=20${direction ? `&direction=${direction}` : ""}`);
export const startMetaConnect = () => call<{ url: string }>("POST", "/connect");
export const disconnectMeta = () => call<MetaWhatsApp>("POST", "/disconnect");
