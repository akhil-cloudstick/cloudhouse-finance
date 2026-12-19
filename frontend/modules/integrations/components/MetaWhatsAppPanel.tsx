"use client";

import { useCallback, useEffect, useState } from "react";
import { useToast } from "@/common/components/ToastProvider";
import { openInBrowser } from "@/common/services/desktopBridge";
import { disconnectMeta, getMetaWhatsApp, listMetaMessages, startMetaConnect } from "@/modules/integrations/services/metaWhatsAppService";
import type { MetaLogPage, MetaWhatsApp } from "@/modules/integrations/types/meta-whatsapp-types";

/* Settings › WhatsApp, Meta part: the number customer messages come from (the shared CloudHouse number, or the
 * business's own once super admin allows it and it is connected through Meta's popup), this month's messages and
 * free messages, the message templates with Meta's approval, and the message log. Hidden when Meta is not set up. */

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
const when = (iso: string | null) => (iso ? new Date(iso).toLocaleString("en-IN", { dateStyle: "medium", timeStyle: "short" }) : "—");
const errText = (e: unknown) => (e instanceof Error && e.message ? e.message : "Something went wrong, please try again.");

const cell: React.CSSProperties = { padding: "8px 10px", borderBottom: "1px solid var(--line, rgba(128,128,128,.25))", textAlign: "left", verticalAlign: "top" };
const statusColor = (s: string) => {
	const v = (s || "").toLowerCase();
	if (["approved", "delivered", "read", "sent", "received", "connected"].includes(v)) return "var(--green, #1a8f4a)";
	if (["rejected", "failed", "paused", "disabled"].includes(v)) return "var(--red, #d33)";
	return "var(--amber, #b7791f)";
};

export function MetaWhatsAppPanel() {
	const toast = useToast();
	const [data, setData] = useState<MetaWhatsApp | null>(null);
	const [hidden, setHidden] = useState(false);
	const [error, setError] = useState("");
	const [busy, setBusy] = useState(false);
	const [waiting, setWaiting] = useState(false);
	const [log, setLog] = useState<MetaLogPage | null>(null);
	const [page, setPage] = useState(1);
	const [direction, setDirection] = useState("");

	const load = useCallback(async () => {
		try {
			setData(await getMetaWhatsApp());
			setError("");
		} catch (e) {
			const msg = errText(e);
			if (/not set up/i.test(msg)) setHidden(true);
			else setError(msg);
		}
	}, []);

	useEffect(() => { void load(); }, [load]);

	useEffect(() => {
		if (hidden) return;
		listMetaMessages(page, direction).then(setLog).catch(() => setLog({ items: [], total: 0, page, limit: 20 }));
	}, [hidden, page, direction]);

	// While Meta's window is open: check every few seconds until the own number shows as connected.
	useEffect(() => {
		if (!waiting) return;
		const t = setInterval(async () => {
			try {
				const d = await getMetaWhatsApp();
				setData(d);
				if (d.own.status === "connected") {
					setWaiting(false);
					toast("Your WhatsApp number is connected");
				}
			} catch {
				/* keep waiting */
			}
		}, 4000);
		const stop = setTimeout(() => setWaiting(false), 15 * 60 * 1000);
		return () => { clearInterval(t); clearTimeout(stop); };
	}, [waiting, toast]);

	const connect = async () => {
		setBusy(true);
		try {
			const { url } = await startMetaConnect();
			if (!openInBrowser(url)) {
				const w = window.open(url, "wa-connect", "width=620,height=760");
				if (!w) window.location.href = url;
			}
			setWaiting(true);
		} catch (e) {
			toast(errText(e));
		} finally {
			setBusy(false);
		}
	};

	const disconnect = async () => {
		setBusy(true);
		try {
			setData(await disconnectMeta());
		} catch (e) {
			toast(errText(e));
		} finally {
			setBusy(false);
		}
	};

	if (hidden) return null;
	if (error && !data) return <p className="set-err">{error}</p>;
	if (!data) return <div className="set-loading"><span className="set-spin" /><span>Loading…</span></div>;

	const o = data.overview;
	const own = data.own;
	const ownOn = own.status === "connected";
	const num = ownOn ? own : o.shared;
	const u = o.usage;
	const pages = log ? Math.max(1, Math.ceil(log.total / (log.limit || 20))) : 1;

	return (
		<div style={{ display: "grid", gap: 18, marginBottom: 24 }}>
			<div className="set-head">
				<h4>WhatsApp (Meta)</h4>
				<span className="set-chip">{o.send_on && o.send_via !== "qr" ? "On" : "Off"}</span>
			</div>

			<dl className="set-meta" style={{ display: "grid", gridTemplateColumns: "minmax(140px, 35%) 1fr", gap: "6px 14px", margin: 0 }}>
				<dt>Number</dt>
				<dd style={{ margin: 0 }}>
					{num.display_phone || "—"} {ownOn ? "(your own)" : "(shared)"}
					{ownOn && !own.templates_ready && " · templates waiting for Meta"}
				</dd>
				{ownOn && (
					<>
						<dt>Display name</dt>
						<dd style={{ margin: 0 }}>{own.display_name || "—"} {own.name_status && `(${own.name_status.toLowerCase()})`}</dd>
					</>
				)}
				<dt>Quality</dt>
				<dd style={{ margin: 0 }}>{num.quality ? num.quality.toLowerCase() : "—"}</dd>
				<dt>Today</dt>
				<dd style={{ margin: 0 }}>{num.used_today} of {num.daily_limit || "unlimited"} customers</dd>
				<dt>This month</dt>
				<dd style={{ margin: 0 }}>{u.sent} sent · {u.free} of {u.free_per_month} free used</dd>
				<dt>Waiting</dt>
				<dd style={{ margin: 0 }}>{o.queued} queued · {o.held} waiting for a reply</dd>
			</dl>

			{data.own_allowed && data.signup_ready && (
				<div style={{ display: "flex", gap: 10, flexWrap: "wrap", alignItems: "center" }}>
					{ownOn ? (
						<button className="btn danger" onClick={disconnect} disabled={busy}>Disconnect own number</button>
					) : (
						<button className="btn" onClick={connect} disabled={busy || waiting}>
							{waiting ? "Waiting for Meta…" : "Use our own number"}
						</button>
					)}
				</div>
			)}

			<div>
				<h5 style={{ margin: "0 0 8px" }}>Message templates</h5>
				<div style={{ overflowX: "auto" }}>
					<table style={{ width: "100%", borderCollapse: "collapse", fontSize: 13 }}>
						<thead>
							<tr><th style={cell}>Message</th><th style={cell}>Wording</th><th style={cell}>Status</th></tr>
						</thead>
						<tbody>
							{data.templates.map((t) => (
								<tr key={t.name}>
									<td style={cell}>{eventLabel(t.event)}</td>
									<td style={{ ...cell, whiteSpace: "pre-wrap" }}>{t.body}{t.buttons.length > 0 && `\n[${t.buttons.join("] [")}]`}</td>
									<td style={{ ...cell, color: statusColor(t.status) }} title={t.reason || undefined}>{(t.status || "not sent").toLowerCase()}</td>
								</tr>
							))}
						</tbody>
					</table>
				</div>
			</div>

			<div>
				<div style={{ display: "flex", gap: 8, alignItems: "center", marginBottom: 8 }}>
					<h5 style={{ margin: 0, flex: 1 }}>Messages</h5>
					{[["", "All"], ["out", "Sent"], ["in", "Replies"]].map(([v, l]) => (
						<button key={v} className={`btn sm${direction === v ? "" : " ghost"}`} onClick={() => { setDirection(v); setPage(1); }}>{l}</button>
					))}
				</div>
				<div style={{ overflowX: "auto" }}>
					<table style={{ width: "100%", borderCollapse: "collapse", fontSize: 13 }}>
						<thead>
							<tr><th style={cell}>When</th><th style={cell}>Phone</th><th style={cell}>Type</th><th style={cell}>Message</th><th style={cell}>Status</th></tr>
						</thead>
						<tbody>
							{!log ? (
								<tr><td style={cell} colSpan={5}>Loading…</td></tr>
							) : log.items.length === 0 ? (
								<tr><td style={cell} colSpan={5}>No messages yet.</td></tr>
							) : (
								log.items.map((m) => (
									<tr key={m.id}>
										<td style={cell}>{when(m.sent_at || m.created_at)}</td>
										<td style={cell}>{m.phone}</td>
										<td style={cell}>{m.direction === "in" ? "Reply" : eventLabel(m.event)}</td>
										<td style={{ ...cell, whiteSpace: "pre-wrap", maxWidth: 360 }}>{m.body || m.template || "—"}</td>
										<td style={{ ...cell, color: statusColor(m.status) }} title={m.error || undefined}>{m.status}</td>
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
		</div>
	);
}

/** Settings › WhatsApp: Meta first, then the QR link (kept until every business has moved to Meta). */
export function WhatsAppSettingsPanel({ QrPanel }: { QrPanel: () => React.ReactNode }) {
	return (
		<>
			<MetaWhatsAppPanel />
			<QrPanel />
		</>
	);
}
