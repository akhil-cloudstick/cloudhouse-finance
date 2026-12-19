import type { WaPeriod } from "../types/whatsapp-types";

/* Small helpers shared by the console's WhatsApp screens. */

export const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

export const inr = (v: number) => "₹" + (v || 0).toLocaleString("en-IN", { minimumFractionDigits: 2, maximumFractionDigits: 2 });

export const count = (v: number) => (v || 0).toLocaleString("en-IN");

const EVENTS: Record<string, string> = {
  bill: "Bill",
  payment_received: "Payment received",
  order_ready: "Order ready",
  offer: "Offer",
  coupon: "Coupon",
  due_reminder: "Due reminder",
  overdue_reminder: "Overdue reminder",
  loan_update: "Loan update",
  esign_link: "eSign link",
  general_update: "General update",
  opener: "Opener",
  otp: "OTP",
  auto_reply: "Auto-reply",
  which_business: "Which business?",
  optout: "Stop confirmation",
};

export const eventLabel = (e: string) => EVENTS[e] ?? (e ? e.replace(/_/g, " ") : "Other");

export const modeLabel = (m: string) => (m === "own" ? "Own number" : m === "mixed" ? "Shared + own" : "Shared");

export const sendViaLabel = (v: string) => (v === "meta" ? "Meta" : v === "qr" ? "QR (old)" : "Auto");

export const thisMonth = (): WaPeriod => {
  const d = new Date();
  return { period: "month", year: d.getFullYear(), month: d.getMonth() + 1 };
};

export const periodLabel = (p: WaPeriod) => (p.period === "year" ? String(p.year) : `${MONTHS[p.month - 1]} ${p.year}`);
