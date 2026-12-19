// WhatsApp through Meta as the business admin sees it (backend common/wameta).

export type MetaNumber = {
	mode: string;
	display_phone: string;
	display_name: string;
	name_status: string;
	quality: string;
	tier: string;
	daily_limit: number;
	used_today: number;
	status: string;
	templates_ready: boolean;
};

export type MetaTemplate = { event: string; name: string; category: string; header: string; body: string; buttons: string[]; status: string; reason: string };

export type MetaUsage = { sent: number; billable: number; free: number; to_invoice: number; free_per_month: number; by_type: { event: string; sent: number }[] };

export type MetaWhatsApp = {
	overview: { ready: boolean; send_on: boolean; send_via: string; number: MetaNumber; shared: MetaNumber; usage: MetaUsage; queued: number; held: number };
	own: MetaNumber;
	own_allowed: boolean;
	signup_ready: boolean;
	templates: MetaTemplate[];
};

export type MetaMessage = { id: number; phone: string; direction: "in" | "out"; event: string; body: string; template: string; status: string; error: string; created_at: string; sent_at: string | null };

export type MetaLogPage = { items: MetaMessage[]; total: number; page: number; limit: number };
