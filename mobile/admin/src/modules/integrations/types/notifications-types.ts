export type NotifyChannel = "whatsapp" | "sms" | "email";

export type NotifyGroup = { key: string; label: string; allowed: NotifyChannel[]; enabled: NotifyChannel[] };

export type NotifyChannelUsage = {
  sent: number;
  units: number;
  free: number;
  free_per_month: number;
  free_left: number;
  to_invoice: number;
  amount: number;
  failed: number;
};

export type NotifySettings = {
  groups: NotifyGroup[];
  usage: Partial<Record<NotifyChannel, NotifyChannelUsage>>;
  year: number;
  month: number;
};

export type NotifyMessage = {
  id: number;
  channel: string;
  event: string;
  recipient: string;
  recipient_name: string;
  subject: string;
  body: string;
  parts: number;
  status: string;
  error: string;
  created_at: string;
  sent_at: string | null;
};

export type NotifyLogPage = { items: NotifyMessage[]; total: number; page: number; size: number };
