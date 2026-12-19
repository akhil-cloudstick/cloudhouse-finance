import { useCallback, useEffect, useState } from "react";
import { Pressable, StyleSheet, View } from "react-native";
import { C, Txt, toast } from "@/common/components/ui";
import { SwitchToggle } from "@/common/components/ui/SwitchToggle";
import { useAuth } from "@/common/providers/AuthProvider";
import { getNotifySettings, listNotifyLog, retryNotify, saveNotifyEnabled } from "@/modules/integrations/services/notificationsService";
import type { NotifyChannel, NotifyGroup, NotifyLogPage, NotifySettings } from "@/modules/integrations/types/notifications-types";

/* Settings › Notifications (the same as the web app): which channels each kind of message goes by (only the ones the
 * provider allowed; a kind with one allowed channel always uses it), this month's messages per channel and the SMS /
 * email log. */

const CHANNELS: NotifyChannel[] = ["whatsapp", "sms", "email"];
const channelLabel = (c: string) => (c === "sms" ? "SMS" : c === "email" ? "Email" : "WhatsApp");
const EVENTS: Record<string, string> = {
  payment_received: "Payment received",
  due_reminder: "Due reminder",
  overdue_reminder: "Overdue reminder",
  loan_update: "Loan update",
  document_ready: "Document",
  otp: "Sign-in code",
  admin_alert: "Admin alert",
};
const eventLabel = (e: string) => EVENTS[e] ?? (e ? e.replace(/_/g, " ") : "Other");
const STATUS: Record<string, string> = { queued: "Queued", sending: "Sending", sent: "Sent", failed: "Failed", skipped: "Skipped" };
const errText = (e: unknown) => (e instanceof Error && e.message ? e.message : "Something went wrong, please try again.");
const when = (iso: string | null) => (iso ? new Date(iso).toLocaleString("en-IN", { dateStyle: "medium", timeStyle: "short" }) : "—");
const inr = (n: number) => `₹${(n || 0).toLocaleString("en-IN", { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;
const tone = (st: string) => (st === "sent" ? C.green : st === "failed" ? C.red : C.amber);

function Row({ label, value }: { label: string; value: string }) {
  return (
    <View style={s.row}>
      <Txt style={s.label}>{label}</Txt>
      <Txt style={s.value}>{value}</Txt>
    </View>
  );
}

export function NotificationsPanel() {
  const { can } = useAuth();
  const canUpdate = can("Notification_Settings", "can_update_notification_settings");
  const [data, setData] = useState<NotifySettings | null>(null);
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    getNotifySettings()
      .then((d) => {
        setData(d);
        setError("");
      })
      .catch((e) => setError(errText(e)));
  }, []);

  async function toggle(g: NotifyGroup, c: NotifyChannel, on: boolean) {
    const next = on ? CHANNELS.filter((x) => x === c || g.enabled.includes(x)) : g.enabled.filter((x) => x !== c);
    setSaving(true);
    try {
      setData(await saveNotifyEnabled({ [g.key]: next }));
    } catch (e) {
      toast.error("Could not save", errText(e));
    } finally {
      setSaving(false);
    }
  }

  if (error && !data) return <Txt style={s.err}>{error}</Txt>;
  if (!data) return <Txt style={s.muted}>Loading…</Txt>;

  const used = CHANNELS.filter((c) => data.groups.some((g) => g.allowed.includes(c)));
  const month = new Date(data.year, data.month - 1).toLocaleString("en-IN", { month: "long", year: "numeric" });

  return (
    <View style={s.wrap}>
      {used.length > 0 && <Txt style={s.h}>{month}</Txt>}
      {used.map((c) => {
        const u = data.usage[c];
        return (
          <View key={c} style={s.item}>
            <Txt style={s.itemTitle}>{channelLabel(c)}</Txt>
            <Row label="Sent" value={`${u?.sent ?? 0}${c === "sms" && u && u.units !== u.sent ? ` (${u.units} parts)` : ""}`} />
            <Row label="Free left" value={u ? `${u.free_left} of ${u.free_per_month}` : "—"} />
            <Row label="Amount" value={inr(u?.amount ?? 0)} />
          </View>
        );
      })}

      <Txt style={s.h}>Send messages by</Txt>
      {data.groups.map((g) => (
        <View key={g.key} style={s.item}>
          <Txt style={s.itemTitle}>{g.label}</Txt>
          {g.allowed.length === 0 ? (
            <Txt style={s.muted}>—</Txt>
          ) : (
            g.allowed.map((c) => (
              <View key={c} style={s.row}>
                <Txt style={s.label}>{channelLabel(c)}</Txt>
                {g.allowed.length === 1 ? (
                  <Txt style={s.value}>Always</Txt>
                ) : (
                  <SwitchToggle value={g.enabled.includes(c)} disabled={!canUpdate || saving} onValueChange={(v) => toggle(g, c, v)} />
                )}
              </View>
            ))
          )}
        </View>
      ))}

      {(used.includes("sms") || used.includes("email")) && <NotifyLog canRetry={canUpdate} />}
    </View>
  );
}

function NotifyLog({ canRetry }: { canRetry: boolean }) {
  const [log, setLog] = useState<NotifyLogPage | null>(null);
  const [channel, setChannel] = useState("");

  const load = useCallback(() => {
    listNotifyLog(1, channel)
      .then(setLog)
      .catch(() => setLog({ items: [], total: 0, page: 1, size: 20 }));
  }, [channel]);

  useEffect(() => {
    load();
  }, [load]);

  async function retry(id: number) {
    try {
      await retryNotify(id);
      toast.success("Queued again");
      load();
    } catch (e) {
      toast.error("Could not retry", errText(e));
    }
  }

  return (
    <>
      <Txt style={s.h}>SMS and email log</Txt>
      <View style={s.tabs}>
        {[["", "All"], ["sms", "SMS"], ["email", "Email"]].map(([v, l]) => (
          <Pressable key={v} onPress={() => setChannel(v)} style={[s.tab, channel === v && s.tabOn]}>
            <Txt style={[s.tabTxt, channel === v && s.tabTxtOn]}>{l}</Txt>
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
              <Txt style={s.itemTitle}>
                {channelLabel(m.channel)} · {eventLabel(m.event)}
              </Txt>
              <Txt style={[s.status, { color: tone(m.status) }]}>{STATUS[m.status] ?? m.status}</Txt>
            </View>
            <Txt style={s.muted}>{m.recipient_name ? `${m.recipient_name} · ` : ""}{m.recipient}</Txt>
            <Txt style={s.muted} numberOfLines={4}>{m.channel === "email" ? m.subject : m.body || "—"}</Txt>
            {m.error ? <Txt style={[s.small, { color: C.red }]}>{m.error}</Txt> : null}
            <View style={s.itemHead}>
              <Txt style={s.small}>{when(m.sent_at || m.created_at)}</Txt>
              {canRetry && (m.status === "failed" || m.status === "skipped") ? (
                <Pressable onPress={() => retry(m.id)} hitSlop={8}>
                  <Txt style={s.link}>Retry</Txt>
                </Pressable>
              ) : null}
            </View>
          </View>
        ))
      )}
    </>
  );
}

const s = StyleSheet.create({
  wrap: { gap: 10, paddingBottom: 18 },
  h: { fontSize: 15, fontWeight: "700", color: C.ink, marginTop: 8 },
  row: { flexDirection: "row", justifyContent: "space-between", alignItems: "center", gap: 12, minHeight: 30 },
  label: { color: C.muted, fontSize: 13 },
  value: { color: C.ink, fontSize: 13, flexShrink: 1, textAlign: "right" },
  item: { borderWidth: 1, borderColor: C.line, borderRadius: 10, padding: 10, gap: 4, backgroundColor: C.card },
  itemHead: { flexDirection: "row", justifyContent: "space-between", alignItems: "center", gap: 8 },
  itemTitle: { color: C.ink, fontWeight: "600", fontSize: 13, flexShrink: 1 },
  status: { fontSize: 12, fontWeight: "600" },
  muted: { color: C.muted, fontSize: 12.5 },
  small: { color: C.muted, fontSize: 11 },
  link: { color: C.brandDeep, fontSize: 12.5, fontWeight: "600" },
  err: { color: C.red, fontSize: 13 },
  tabs: { flexDirection: "row", gap: 6 },
  tab: { paddingHorizontal: 12, paddingVertical: 6, borderRadius: 16, borderWidth: 1, borderColor: C.line },
  tabOn: { backgroundColor: C.brandDeep, borderColor: C.brandDeep },
  tabTxt: { color: C.ink, fontSize: 12.5 },
  tabTxtOn: { color: "#fff" },
});
