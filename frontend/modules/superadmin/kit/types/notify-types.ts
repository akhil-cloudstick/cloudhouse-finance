import type { WaPeriod } from "./whatsapp-types";

/* WhatsApp, SMS and email in the console: the shapes the product's super admin API answers with (common/notify in
 * Gold and POS), and the adapter a product passes to the kit's messaging screens. No data calls in the kit. */

export type NtChannel = "whatsapp" | "sms" | "email";

/** One message type's channels: allowed by super admin, turned on by the business. */
export type NtGroup = { key: string; label: string; allowed: NtChannel[]; enabled: NtChannel[] };

export type NtUsage = {
  business_id: number;
  name: string;
  channel: string;
  sent: number;
  /** SMS parts or emails charged to the business */
  units: number;
  free: number;
  to_invoice: number;
  cost: number;
  amount: number;
  platform: number;
  failed: number;
  queued: number;
};

export type NtRate = { channel: string; free_per_month: number; price: number; cost: number };

export type NtRates = { sms: NtRate; email: NtRate };

export type NtStatus = { sms_ready: boolean; email_ready: boolean; sending: boolean; sms_sender: string; mail_domain: string };

export type NtReport = { year: number; month: number; channel: string; items: NtUsage[]; total: NtUsage; rates: NtRates };

export type NtAllRow = {
  business_id: number;
  name: string;
  channels: Partial<Record<NtChannel, NtUsage>>;
  sent: number;
  cost: number;
  amount: number;
};

export type NtAllReport = { year: number; month: number; channel: "all"; items: NtAllRow[]; total: NtAllRow };

export type NtBusinessUsage = NtUsage & {
  free_per_month: number;
  price: number;
  by_type: { event: string; sent: number; units: number }[];
  by_month: (NtUsage & { month: number })[];
};

/** A business's own rate for a channel; null = the product default. */
export type NtBusinessRate = { business_id: number; channel: string; free_per_month: number | null; price: number | null };

export type NtBusiness = {
  groups: NtGroup[];
  rates: Partial<Record<"sms" | "email", NtBusinessRate>>;
  default_rates: NtRates;
  /** sms / email: NtBusinessUsage; whatsapp: the WhatsApp usage shape (billable, meta_cost) */
  usage: { sms?: NtBusinessUsage; email?: NtBusinessUsage; whatsapp?: { sent: number; billable: number; free: number; to_invoice: number; meta_cost: number; amount: number; failed: number } };
  year: number;
  month: number;
};

export type NtMessage = {
  id: number;
  channel: string;
  event: string;
  group: string;
  audience: string;
  recipient: string;
  recipient_name: string;
  subject: string;
  body: string;
  template: string;
  parts: number;
  status: string;
  attempts: number;
  error: string;
  cost: number;
  charge_to: string;
  created_at: string;
  sent_at: string | null;
};

export type NtLogPage = { items: NtMessage[]; total: number; page: number; size: number };

export type NtLogFilter = { page: number; size: number; channel?: string; status?: string; search?: string };

export type NtSmsTemplate = { event: string; template_id: string; dlt_id: string; text: string; label: string; group: string; default_text: string };

export type NotifyAdapter = {
  usage: (channel: "sms" | "email", p: WaPeriod) => Promise<NtReport>;
  usageAll: (p: WaPeriod) => Promise<NtAllReport>;
  rates: () => Promise<{ rates: NtRates; status: NtStatus }>;
  saveRate: (r: { channel: string; free_per_month?: number; price?: number; cost?: number }, reason: string) => Promise<unknown>;
  smsTemplates: () => Promise<NtSmsTemplate[]>;
  saveSmsTemplate: (event: string, t: { template_id: string; dlt_id: string; text: string }) => Promise<NtSmsTemplate[]>;
  business: (businessId: number, p: WaPeriod) => Promise<NtBusiness>;
  saveAllowed: (businessId: number, allowed: Record<string, NtChannel[]>, reason: string) => Promise<NtBusiness>;
  saveBusinessRate: (businessId: number, r: { channel: string; free_per_month: number | null; price: number | null }, reason: string) => Promise<NtBusiness>;
  messages: (businessId: number, f: NtLogFilter) => Promise<NtLogPage>;
  /** False hides the product-wide actions (rates, SMS templates). */
  canManageProduct: boolean;
  /** False hides the business's Edit buttons. */
  canEditBusiness: boolean;
};
