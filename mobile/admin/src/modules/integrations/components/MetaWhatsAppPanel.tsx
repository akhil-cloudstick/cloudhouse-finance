import { useCallback, useEffect, useState } from "react";
import { AppState, Linking, Pressable, StyleSheet, View } from "react-native";
import { C, PrimaryButton, Txt, toast } from "@/common/components/ui";
import { disconnectMeta, getMetaWhatsApp, listMetaMessages, startMetaConnect } from "@/modules/integrations/services/metaWhatsAppService";
import type { MetaLogPage, MetaWhatsApp } from "@/modules/integrations/types/meta-whatsapp-types";

/* Settings › WhatsApp, Meta part (the same as the web app): the number customer messages come from, this month's
 * messages and free messages, the templates with Meta's approval, the message log, and "Use our own number", which
 * opens Meta's signup in the phone's browser. Hidden when Meta is not set up. */

const EVENTS: Record<string, string> = {
  payment_received: "Payment received",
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
const eventLabel = (e: string) => EVENTS[e] ?? (e ? e.replace(/_/g, " ") : "Other");
const errText = (e: unknown) => (e instanceof Error && e.message ? e.message : "Something went wrong, please try again.");
const when = (iso: string | null) => (iso ? new Date(iso).toLocaleString("en-IN", { dateStyle: "medium", timeStyle: "short" }) : "—");
const tone = (s: string) => {
  const v = (s || "").toLowerCase();
  if (["approved", "delivered", "read", "sent", "received", "connected"].includes(v)) return C.green;
  if (["rejected", "failed", "paused", "disabled"].includes(v)) return C.red;
  return C.amber;
};

function Row({ label, value }: { label: string; value: string }) {
  return (
    <View style={s.row}>
      <Txt style={s.label}>{label}</Txt>
      <Txt style={s.value}>{value}</Txt>
    </View>
  );
}

export function MetaWhatsAppPanel() {
  const [data, setData] = useState<MetaWhatsApp | null>(null);
  const [hidden, setHidden] = useState(false);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [waiting, setWaiting] = useState(false);
  const [log, setLog] = useState<MetaLogPage | null>(null);
  const [direction, setDirection] = useState("");

  const load = useCallback(async () => {
    try {
      const d = await getMetaWhatsApp();
      setData(d);
      setError("");
      return d;
    } catch (e) {
      const msg = errText(e);
      if (/not set up/i.test(msg)) setHidden(true);
      else setError(msg);
      return null;
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  useEffect(() => {
    if (hidden) return;
    listMetaMessages(1, direction).then(setLog).catch(() => setLog({ items: [], total: 0, page: 1, limit: 20 }));
  }, [hidden, direction]);

  // Back from Meta's signup in the browser: check whether the own number is connected now.
  useEffect(() => {
    if (!waiting) return;
    const sub = AppState.addEventListener("change", async (st) => {
      if (st !== "active") return;
      const d = await load();
      if (d?.own.status === "connected") {
        setWaiting(false);
        toast.success("Your WhatsApp number is connected");
      }
    });
    return () => sub.remove();
  }, [waiting, load]);

  async function connect() {
    setBusy(true);
    try {
      const { url } = await startMetaConnect();
      await Linking.openURL(url);
      setWaiting(true);
    } catch (e) {
      toast.error("Could not start", errText(e));
    } finally {
      setBusy(false);
    }
  }

  async function disconnect() {
    setBusy(true);
    try {
      setData(await disconnectMeta());
    } catch (e) {
      toast.error("Could not disconnect", errText(e));
    } finally {
      setBusy(false);
    }
  }

  if (hidden) return null;
  if (error && !data) return <Txt style={s.err}>{error}</Txt>;
  if (!data) return <Txt style={s.muted}>Loading…</Txt>;

  const o = data.overview;
  const own = data.own;
  const ownOn = own.status === "connected";
  const num = ownOn ? own : o.shared;
  const u = o.usage;

  return (
    <View style={s.wrap}>
      <Txt style={s.h}>WhatsApp (Meta)</Txt>
      <Row label="Sending" value={o.send_on && o.send_via !== "qr" ? "On" : "Off"} />
      <Row label="Number" value={`${num.display_phone || "—"} ${ownOn ? "(your own)" : "(shared)"}`} />
      {ownOn && <Row label="Display name" value={`${own.display_name || "—"}${own.name_status ? ` (${own.name_status.toLowerCase()})` : ""}`} />}
      <Row label="Quality" value={num.quality ? num.quality.toLowerCase() : "—"} />
      <Row label="Today" value={`${num.used_today} of ${num.daily_limit || "unlimited"} customers`} />
      <Row label="This month" value={`${u.sent} sent · ${u.free} of ${u.free_per_month} free used`} />
      <Row label="Waiting" value={`${o.queued} queued · ${o.held} waiting for a reply`} />

      {data.own_allowed && data.signup_ready &&
        (ownOn ? (
          <PrimaryButton label="Disconnect own number" variant="danger" onPress={disconnect} loading={busy} />
        ) : (
          <PrimaryButton label={waiting ? "Waiting for Meta…" : "Use our own number"} onPress={connect} loading={busy} disabled={waiting} />
        ))}

      <Txt style={s.h}>Message templates</Txt>
      {data.templates.map((t) => (
        <View key={t.name} style={s.item}>
          <View style={s.itemHead}>
            <Txt style={s.itemTitle}>{eventLabel(t.event)}</Txt>
            <Txt style={[s.status, { color: tone(t.status) }]}>{(t.status || "not sent").toLowerCase()}</Txt>
          </View>
          <Txt style={s.muted}>{t.body}{t.buttons.length > 0 ? `\n[${t.buttons.join("] [")}]` : ""}</Txt>
        </View>
      ))}

      <Txt style={s.h}>Messages</Txt>
      <View style={s.tabs}>
        {[["", "All"], ["out", "Sent"], ["in", "Replies"]].map(([v, l]) => (
          <Pressable key={v} onPress={() => setDirection(v)} style={[s.tab, direction === v && s.tabOn]}>
            <Txt style={[s.tabTxt, direction === v && s.tabTxtOn]}>{l}</Txt>
          </Pressable>
        ))}
      </View>
      {!log ? (
        <Txt style={s.muted}>Loading…</Txt>
      ) : log.items.length === 0 ? (
        <Txt style={s.muted}>No messages yet.</Txt>
      ) : (
        log.items.map((m) => (
          <View key={m.id} style={s.item}>
            <View style={s.itemHead}>
              <Txt style={s.itemTitle}>{m.direction === "in" ? "Reply" : eventLabel(m.event)} · {m.phone}</Txt>
              <Txt style={[s.status, { color: tone(m.status) }]}>{m.status}</Txt>
            </View>
            <Txt style={s.muted} numberOfLines={4}>{m.body || m.template || "—"}</Txt>
            <Txt style={s.small}>{when(m.sent_at || m.created_at)}</Txt>
          </View>
        ))
      )}
    </View>
  );
}

const s = StyleSheet.create({
  wrap: { gap: 10, paddingBottom: 18 },
  h: { fontSize: 15, fontWeight: "700", color: C.ink, marginTop: 8 },
  row: { flexDirection: "row", justifyContent: "space-between", gap: 12 },
  label: { color: C.muted, fontSize: 13 },
  value: { color: C.ink, fontSize: 13, flexShrink: 1, textAlign: "right" },
  item: { borderWidth: 1, borderColor: C.line, borderRadius: 10, padding: 10, gap: 4, backgroundColor: C.card },
  itemHead: { flexDirection: "row", justifyContent: "space-between", gap: 8 },
  itemTitle: { color: C.ink, fontWeight: "600", fontSize: 13, flexShrink: 1 },
  status: { fontSize: 12, fontWeight: "600" },
  muted: { color: C.muted, fontSize: 12.5 },
  small: { color: C.muted, fontSize: 11 },
  err: { color: C.red, fontSize: 13 },
  tabs: { flexDirection: "row", gap: 6 },
  tab: { paddingHorizontal: 12, paddingVertical: 6, borderRadius: 16, borderWidth: 1, borderColor: C.line },
  tabOn: { backgroundColor: C.brandDeep, borderColor: C.brandDeep },
  tabTxt: { color: C.ink, fontSize: 12.5 },
  tabTxtOn: { color: "#fff" },
});
