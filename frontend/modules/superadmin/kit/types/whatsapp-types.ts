/* WhatsApp through Meta in the console: the shapes the product's super admin API answers with (common/wameta in Gold
 * and POS), and the adapter a product passes to the kit's WhatsApp screens. No data calls in the kit. */

export type WaUsage = {
  business_id: number;
  name: string;
  /** shared | own | mixed */
  mode: string;
  sent: number;
  billable: number;
  free: number;
  to_invoice: number;
  meta_cost: number;
  amount: number;
  platform: number;
  failed: number;
};

export type WaRates = {
  marketing: number;
  utility: number;
  authentication: number;
  default_price: number;
  default_fee: number;
  default_free: number;
  updated_at?: string;
};

export type WaUsageReport = { year: number; month: number; items: WaUsage[]; total: WaUsage; rates: WaRates };

export type WaSettings = {
  business_id: number;
  own_number_allowed: boolean;
  free_per_month: number;
  free_default: boolean;
  price: number | null;
  fee: number | null;
  /** meta | qr | "" (auto) */
  send_via: string;
};

export type WaNumber = {
  mode: string;
  display_phone: string;
  display_name: string;
  name_status: string;
  quality: string;
  tier: string;
  /** 0 = unlimited */
  daily_limit: number;
  used_today: number;
  status: string;
  templates_ready: boolean;
};

export type WaTemplate = { waba_id: string; name: string; language: string; category: string; status: string; event: string; reason: string };

export type WaTypeCount = { event: string; sent: number; billable: number };

export type WaBusinessUsage = WaUsage & {
  free_per_month: number;
  price: number;
  fee: number;
  by_type: WaTypeCount[];
  by_month: (WaUsage & { month: number })[];
};

export type WaOverview = {
  ready: boolean;
  send_on: boolean;
  send_via: string;
  settings: WaSettings;
  number: WaNumber;
  shared: WaNumber;
  templates: WaTemplate[];
  usage: WaBusinessUsage;
  queued: number;
  held: number;
};

export type WaBusiness = { overview: WaOverview; usage: WaBusinessUsage; year: number; month: number };

export type WaMessage = {
  id: number;
  shop_id: number;
  phone: string;
  direction: "in" | "out";
  kind: string;
  event: string;
  template: string;
  body: string;
  status: string;
  error: string;
  category: string;
  billable: boolean;
  meta_cost: number;
  charge_to: string;
  created_at: string;
  sent_at: string | null;
};

export type WaLogPage = { items: WaMessage[]; total: number; page: number; limit: number };

export type WaPeriod = { period: "month" | "year"; year: number; month: number };

export type WaLogFilter = { page: number; limit: number; direction?: "in" | "out" | ""; status?: string; phone?: string };

/** -1 on free_per_month, price or fee = back to the product default. */
export type WaSettingsInput = {
  own_number_allowed?: boolean;
  free_per_month?: number;
  price?: number;
  fee?: number;
  send_via?: "meta" | "qr" | "auto";
};

export type WaMoveInput = { business_ids?: number[]; all?: boolean; send_via: "meta" | "qr" | "auto" };

/** One of the product's templates: its wording and its approval with Meta. */
export type WaTemplateInfo = {
  event: string;
  name: string;
  category: string;
  header: string;
  body: string;
  buttons: string[];
  status: string;
  reason: string;
};

export type WhatsAppAdapter = {
  templates: () => Promise<WaTemplateInfo[]>;
  syncTemplates: () => Promise<WaTemplateInfo[]>;
  usage: (p: WaPeriod) => Promise<WaUsageReport>;
  rates: () => Promise<WaRates>;
  saveRates: (r: Partial<WaRates>, reason: string) => Promise<WaRates>;
  business: (businessId: number, p: WaPeriod) => Promise<WaBusiness>;
  saveBusiness: (businessId: number, input: WaSettingsInput, reason: string) => Promise<WaBusiness>;
  messages: (businessId: number, f: WaLogFilter) => Promise<WaLogPage>;
  moveToMeta: (input: WaMoveInput, reason: string) => Promise<{ changed: number }>;
  /** False hides the product-wide actions (rates, move to Meta): a vendor sees them read only. */
  canManageProduct: boolean;
  /** False hides the business settings Edit button. */
  canEditBusiness: boolean;
};
