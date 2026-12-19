import { apiRawFetch } from "@/common/services/httpClient";
import { employeeId } from "@/common/offline/session";
import type { NotifyLogPage, NotifySettings } from "@/modules/settings/types/notifications-types";

/* Settings › Notifications: /users/:user_id/notifications…, answers kept in snake_case. */

const base = () => `/users/${employeeId() ?? 0}/notifications`;

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
	const res = await apiRawFetch(`${base()}${path}`, {
		method,
		headers: { "Content-Type": "application/json" },
		body: body === undefined ? undefined : JSON.stringify(body),
	});
	let json: { success?: boolean; data?: T; error?: string } | undefined;
	try {
		json = await res.json();
	} catch {
		/* non-JSON body */
	}
	if (!res.ok || json?.success === false) throw new Error(json?.error || "The request failed, please try again.");
	return json?.data as T;
}

export const getNotifySettings = () => call<NotifySettings>("GET", "");
export const saveNotifyEnabled = (enabled: Record<string, string[]>) => call<NotifySettings>("PUT", "", { enabled });
export const listNotifyLog = (page: number, channel: string, status: string) => {
	const q = new URLSearchParams({ page: String(page), size: "20" });
	if (channel) q.set("channel", channel);
	if (status) q.set("status", status);
	return call<NotifyLogPage>("GET", `/log?${q.toString()}`);
};
export const retryNotify = (id: number) => call<unknown>("POST", `/log/${id}/retry`, {});
