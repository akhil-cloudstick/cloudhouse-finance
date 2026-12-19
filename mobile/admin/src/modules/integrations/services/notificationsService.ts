import { API_BASE_URL, sessionHeaders } from "@/common/services/httpClient";
import { getToken } from "@/common/services/tokenStorage";
import type { NotifyLogPage, NotifySettings } from "@/modules/integrations/types/notifications-types";

/* Settings › Notifications (the same routes as the web app): /users/:user_id/notifications…, answers in snake_case. */

function employeeIdOf(token: string | null): number {
  try {
    const part = (token ?? "").split(".")[1] ?? "";
    const json = JSON.parse(globalThis.atob(part.replace(/-/g, "+").replace(/_/g, "/")));
    return Number(json.employeeId) || 0;
  } catch {
    return 0;
  }
}

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  const id = employeeIdOf(await getToken());
  const headers = { ...(await sessionHeaders()), "Content-Type": "application/json" };
  const res = await fetch(`${API_BASE_URL}/users/${id}/notifications${path}`, {
    method,
    headers,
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
export const listNotifyLog = (page: number, channel: string) =>
  call<NotifyLogPage>("GET", `/log?page=${page}&size=20${channel ? `&channel=${channel}` : ""}`);
export const retryNotify = (id: number) => call<unknown>("POST", `/log/${id}/retry`, {});
