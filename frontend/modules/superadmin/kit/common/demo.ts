/* Production / Demo businesses — the small rules every console shares.
 * A demo business has a sign-in code and an end date; after that date its own
 * users are blocked (the super admin can still open it). Extending or
 * converting it to production re-opens it. */

export type AccessMode = "production" | "demo";

/** The two fields every product reports for a business. */
export type DemoInfo = { isDemo: boolean; expiresAt: string | null };

export const DEMO_MIN_DAYS = 1;
export const DEMO_MAX_DAYS = 365;
export const DEMO_FALLBACK_DAYS = 7;

const CODE_ALPHABET = "abcdefghjkmnpqrstuvwxyz23456789";

/** A random, easy-to-read demo sign-in code, e.g. "demo-k7q2x9". Editable by the user. */
export function generateDemoCode(): string {
  const bytes = new Uint8Array(6);
  if (typeof crypto !== "undefined" && crypto.getRandomValues) crypto.getRandomValues(bytes);
  else for (let i = 0; i < bytes.length; i++) bytes[i] = Math.floor(Math.random() * 256);
  let out = "demo-";
  for (const b of bytes) out += CODE_ALPHABET[b % CODE_ALPHABET.length];
  return out;
}

/** The code rule both products accept: lowercase letters, digits and dashes, starting with a letter or digit. */
export const DEMO_CODE_PATTERN = /^[a-z0-9][a-z0-9-]*$/;

export function demoDaysProblem(raw: string): string {
  const n = Number(raw);
  if (!raw.trim() || !Number.isInteger(n)) return "Enter a whole number of days.";
  if (n < DEMO_MIN_DAYS || n > DEMO_MAX_DAYS) return `Days must be between ${DEMO_MIN_DAYS} and ${DEMO_MAX_DAYS}.`;
  return "";
}

/** Whole days left until the end date (negative once it has passed); null when there is no end date. */
export function demoDaysLeft(expiresAt: string | null | undefined, now: Date = new Date()): number | null {
  if (!expiresAt) return null;
  const end = new Date(expiresAt).getTime();
  if (Number.isNaN(end)) return null;
  return Math.ceil((end - now.getTime()) / 86_400_000);
}

export function demoExpired(expiresAt: string | null | undefined, now: Date = new Date()): boolean {
  const d = demoDaysLeft(expiresAt, now);
  return d !== null && new Date(expiresAt as string).getTime() < now.getTime();
}

/** "Expired 3 days ago", "Ends today", "5 days left". */
export function demoLabel(expiresAt: string | null | undefined, now: Date = new Date()): string {
  const d = demoDaysLeft(expiresAt, now);
  if (d === null) return "No end date";
  if (demoExpired(expiresAt, now)) {
    const ago = Math.max(1, Math.floor((now.getTime() - new Date(expiresAt as string).getTime()) / 86_400_000));
    return ago === 1 ? "Expired 1 day ago" : `Expired ${ago} days ago`;
  }
  if (d <= 0) return "Ends today";
  return d === 1 ? "1 day left" : `${d} days left`;
}
