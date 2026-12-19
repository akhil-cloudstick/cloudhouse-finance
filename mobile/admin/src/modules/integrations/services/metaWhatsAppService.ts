import { API_BASE_URL, sessionHeaders } from "@/common/services/httpClient";
import { getToken } from "@/common/services/tokenStorage";
import type { MetaLogPage, MetaWhatsApp } from "@/modules/integrations/types/meta-whatsapp-types";

/* WhatsApp through Meta for Settings › WhatsApp (the same routes as the web app). These were written against the
 * current contract (/users/:user_id/integrations/whatsapp/meta…), so the path is built here and answers stay in
 * snake_case. */

function employeeIdOf(token: string | null): number {
  try {
    const part = (token ?? "").split(".")[1] ?? "";
    const json = JSON.parse(globalThis.atob(part.replace(/-/g, "+").replace(/_/g, "/")));
    return Number(json.employeeId) || 0;
  } catch {
    return 0;
  }
}

async function call<T>(method: string, path: string): Promise<T> {
  const id = employeeIdOf(await getToken());
  const headers = { ...(await sessionHeaders()), "Content-Type": "application/json" };
  const res = await fetch(`${API_BASE_URL}/users/${id}/integrations/whatsapp/meta${path}`, { method, headers });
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
