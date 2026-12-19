import type { NtChannel } from "../types/notify-types";

/* Small helpers shared by the console's messaging screens. */

export const CHANNELS: NtChannel[] = ["whatsapp", "sms", "email"];

export const channelLabel = (c: string) => (c === "sms" ? "SMS" : c === "email" ? "Email" : "WhatsApp");

export const statusLabel = (s: string) =>
  ({ queued: "Queued", sending: "Sending", sent: "Sent", failed: "Failed", skipped: "Skipped" })[s] ?? s;

export const shortDate = (iso: string | null | undefined) =>
  iso ? new Date(iso).toLocaleString("en-IN", { day: "2-digit", month: "short", hour: "2-digit", minute: "2-digit" }) : "—";
