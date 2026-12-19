"use client";

import { useCallback, useEffect, useState } from "react";
import { useToast } from "@/common/components/ToastProvider";
import { useAuth } from "@/common/providers/AuthProvider";
import { getNotifySettings, listNotifyLog, retryNotify, saveNotifyEnabled } from "@/modules/settings/services/notificationsService";
import type { NotifyChannel, NotifyGroup, NotifyLogPage, NotifySettings } from "@/modules/settings/types/notifications-types";

/* Settings › Notifications: which channels each kind of message goes by (only the ones the provider allowed; a kind
 * with one allowed channel always uses it), this month's messages per channel and the SMS / email log. */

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
const when = (iso: string | null) => (iso ? new Date(iso).toLocaleString("en-IN", { dateStyle: "medium", timeStyle: "short" }) : "—");
const inr = (n: number) => `₹${(n || 0).toLocaleString("en-IN", { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;
const errText = (e: unknown) => (e instanceof Error && e.message ? e.message : "Something went wrong, please try again.");
const statusColor = (s: string) => (s === "sent" ? "var(--green, #1a8f4a)" : s === "failed" ? "var(--red, #d33)" : "var(--amber, #b7791f)");

const cell: React.CSSProperties = { padding: "8px 10px", borderBottom: "1px solid var(--line, rgba(128,128,128,.25))", textAlign: "left", verticalAlign: "top" };
const mid: React.CSSProperties = { ...cell, textAlign: "center", verticalAlign: "middle" };

export function NotificationsPanel() {
	const toast = useToast();
	const { can } = useAuth();
	const canUpdate = can("Notification_Settings", "can_update_notification_settings");
	const [data, setData] = useState<NotifySettings | null>(null);
	const [error, setError] = useState("");
	const [saving, setSaving] = useState("");

	useEffect(() => {
		getNotifySettings()
			.then((d) => { setData(d); setError(""); })
			.catch((e) => setError(errText(e)));
	}, []);

	const toggle = async (g: NotifyGroup, c: NotifyChannel, on: boolean) => {
		const next = on ? CHANNELS.filter((x) => x === c || g.enabled.includes(x)) : g.enabled.filter((x) => x !== c);
		setSaving(`${g.key}:${c}`);
		try {
			setData(await saveNotifyEnabled({ [g.key]: next }));
		} catch (e) {
			toast(errText(e));
		} finally {
			setSaving("");
		}
	};

	if (error && !data) return <p className="set-err">{error}</p>;
	if (!data) return <div className="set-loading"><span className="set-spin" /><span>Loading…</span></div>;

	const used = CHANNELS.filter((c) => data.groups.some((g) => g.allowed.includes(c)));
	const month = new Date(data.year, data.month - 1).toLocaleString("en-IN", { month: "long", year: "numeric" });

	return (
		<div style={{ display: "grid", gap: 22 }}>
			<div className="set-head">
				<h4>Notifications</h4>
			</div>

			{used.length > 0 && (
				<div style={{ overflowX: "auto" }}>
					<table style={{ width: "100%", borderCollapse: "collapse", fontSize: 13 }}>
						<thead>
							<tr>
								<th style={cell}>{month}</th>
								<th style={cell}>Sent</th>
								<th style={cell}>Free left</th>
								<th style={cell}>Amount</th>
							</tr>
						</thead>
						<tbody>
							{used.map((c) => {
								const u = data.usage[c];
								return (
									<tr key={c}>
										<td style={cell}>{channelLabel(c)}</td>
										<td style={cell}>
											{u?.sent ?? 0}
											{c === "sms" && u && u.units !== u.sent ? ` (${u.units} parts)` : ""}
										</td>
										<td style={cell}>{u ? `${u.free_left} of ${u.free_per_month}` : "—"}</td>
										<td style={cell}>{inr(u?.amount ?? 0)}</td>
									</tr>
								);
							})}
						</tbody>
					</table>
				</div>
			)}

			<div>
				<h5 style={{ margin: "0 0 8px" }}>Send messages by</h5>
				<div style={{ overflowX: "auto" }}>
					<table style={{ width: "100%", borderCollapse: "collapse", fontSize: 13 }}>
						<thead>
							<tr>
								<th style={cell}>Message</th>
								{used.map((c) => <th key={c} style={{ ...cell, textAlign: "center" }}>{channelLabel(c)}</th>)}
							</tr>
						</thead>
						<tbody>
							{data.groups.map((g) => (
								<tr key={g.key}>
									<td style={cell}>{g.label}</td>
									{used.map((c) => (
										<td key={c} style={mid}>
											{!g.allowed.includes(c) ? (
												<span style={{ opacity: 0.45 }}>—</span>
											) : g.allowed.length === 1 ? (
												<span className="set-chip">Always</span>
											) : (
												<label className="tgl" style={{ marginBottom: 0, justifyContent: "center" }}>
													<input
														type="checkbox"
														aria-label={`${g.label} · ${channelLabel(c)}`}
														checked={g.enabled.includes(c)}
														disabled={!canUpdate || saving !== ""}
														onChange={(e) => toggle(g, c, e.target.checked)}
													/>
													<span className="track" />
												</label>
											)}
										</td>
									))}
								</tr>
							))}
						</tbody>
					</table>
				</div>
			</div>

			{(used.includes("sms") || used.includes("email")) && <NotifyLog canRetry={canUpdate} />}
		</div>
	);
}

function NotifyLog({ canRetry }: { canRetry: boolean }) {
	const toast = useToast();
	const [log, setLog] = useState<NotifyLogPage | null>(null);
	const [page, setPage] = useState(1);
	const [channel, setChannel] = useState("");
	const [status, setStatus] = useState("");

	const load = useCallback(() => {
		listNotifyLog(page, channel, status).then(setLog).catch(() => setLog({ items: [], total: 0, page, size: 20 }));
	}, [page, channel, status]);

	useEffect(() => { load(); }, [load]);

	const retry = async (id: number) => {
		try {
			await retryNotify(id);
			toast("Queued again");
			load();
		} catch (e) {
			toast(errText(e));
		}
	};

	const pages = log ? Math.max(1, Math.ceil(log.total / (log.size || 20))) : 1;
	const pick = (opts: [string, string][], value: string, set: (v: string) => void) =>
		opts.map(([v, l]) => (
			<button key={v} className={`btn sm${value === v ? "" : " ghost"}`} onClick={() => { set(v); setPage(1); }}>{l}</button>
		));

	return (
		<div>
			<div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap", marginBottom: 8 }}>
				<h5 style={{ margin: 0, flex: 1 }}>SMS and email log</h5>
				{pick([["", "All"], ["sms", "SMS"], ["email", "Email"]], channel, setChannel)}
				<span style={{ width: 8 }} />
				{pick([["", "Any"], ["sent", "Sent"], ["failed", "Failed"]], status, setStatus)}
			</div>
			<div style={{ overflowX: "auto" }}>
				<table style={{ width: "100%", borderCollapse: "collapse", fontSize: 13 }}>
					<thead>
						<tr>
							<th style={cell}>When</th>
							<th style={cell}>Channel</th>
							<th style={cell}>To</th>
							<th style={cell}>Type</th>
							<th style={cell}>Message</th>
							<th style={cell}>Status</th>
						</tr>
					</thead>
					<tbody>
						{!log ? (
							<tr><td style={cell} colSpan={6}>Loading…</td></tr>
						) : log.items.length === 0 ? (
							<tr><td style={cell} colSpan={6}>No messages yet.</td></tr>
						) : (
							log.items.map((m) => (
								<tr key={m.id}>
									<td style={cell}>{when(m.sent_at || m.created_at)}</td>
									<td style={cell}>{channelLabel(m.channel)}</td>
									<td style={cell}>{m.recipient_name ? `${m.recipient_name} · ` : ""}{m.recipient}</td>
									<td style={cell}>{eventLabel(m.event)}</td>
									<td style={{ ...cell, whiteSpace: "pre-wrap", maxWidth: 360 }}>{m.channel === "email" ? m.subject : m.body || "—"}</td>
									<td style={{ ...cell, color: statusColor(m.status) }} title={m.error || undefined}>
										{STATUS[m.status] ?? m.status}
										{canRetry && (m.status === "failed" || m.status === "skipped") && (
											<button className="btn sm ghost" style={{ marginLeft: 8 }} onClick={() => retry(m.id)}>Retry</button>
										)}
									</td>
								</tr>
							))
						)}
					</tbody>
				</table>
			</div>
			{pages > 1 && (
				<div style={{ display: "flex", gap: 8, justifyContent: "flex-end", alignItems: "center", marginTop: 8 }}>
					<button className="btn sm" disabled={page <= 1} onClick={() => setPage(page - 1)}>‹</button>
					<span>{page} / {pages}</span>
					<button className="btn sm" disabled={page >= pages} onClick={() => setPage(page + 1)}>›</button>
				</div>
			)}
		</div>
	);
}
