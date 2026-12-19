import { useCallback, useEffect, useState, type HTMLAttributes, type KeyboardEvent } from "react";
import { Seg } from "./Seg";
import { Stat } from "./Stat";
import { WaPeriodPicker, WhatsAppUsage } from "./WhatsAppUsage";
import { NotifyRatesModal, SmsTemplatesModal } from "./NotifyModals";
import { count, inr, periodLabel, thisMonth } from "../common/whatsapp";
import { channelLabel } from "../common/notify";
import type { WaPeriod, WhatsAppAdapter } from "../types/whatsapp-types";
import type { NotifyAdapter, NtAllReport, NtRates, NtReport, NtStatus, NtUsage } from "../types/notify-types";
import "../styles/whatsapp.css";
import "../styles/notify.css";

/* The product's messaging usage: All | WhatsApp | SMS | Email. WhatsApp is the existing WhatsApp report; SMS and
 * email show every business's messages for the period — sent, free, to invoice, what we paid MSG91 and the amount to
 * invoice; All adds the three up per business for one invoice figure. A row opens that business. */

type Tab = "all" | "whatsapp" | "sms" | "email";

type Props = {
  adapter: NotifyAdapter;
  whatsapp: WhatsAppAdapter;
  onOpenBusiness?: (businessId: number) => void;
};

const errText = (err: unknown) => (err instanceof Error ? err.message : "Something went wrong.");

export function NotifyUsage({ adapter, whatsapp, onOpenBusiness }: Props) {
  const [tab, setTab] = useState<Tab>("all");
  const open = onOpenBusiness ? { onOpenBusiness } : {};
  return (
    <div className="sa-wa">
      <div className="sa-wa-bar">
        <Seg
          value={tab}
          options={[["all", "All"], ["whatsapp", "WhatsApp"], ["sms", "SMS"], ["email", "Email"]]}
          onChange={(v) => setTab(v as Tab)}
        />
      </div>
      {tab === "whatsapp" ? (
        <WhatsAppUsage adapter={whatsapp} {...open} />
      ) : tab === "all" ? (
        <AllUsage adapter={adapter} {...open} />
      ) : (
        <ChannelUsage key={tab} channel={tab} adapter={adapter} {...open} />
      )}
    </div>
  );
}

function rowProps(id: number, onOpen?: (id: number) => void) {
  if (!onOpen) return {};
  return {
    className: "sa-wa-row",
    tabIndex: 0,
    onClick: () => onOpen(id),
    onKeyDown: (e: KeyboardEvent) => {
      if (e.key === "Enter" || e.key === " ") {
        e.preventDefault();
        onOpen(id);
      }
    },
  };
}

function ChannelUsage({ channel, adapter, onOpenBusiness }: { channel: "sms" | "email"; adapter: NotifyAdapter; onOpenBusiness?: (id: number) => void }) {
  const [period, setPeriod] = useState<WaPeriod>(thisMonth);
  const [report, setReport] = useState<NtReport | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [rates, setRates] = useState<{ rates: NtRates; status: NtStatus } | null>(null);
  const [showTemplates, setShowTemplates] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      setReport(await adapter.usage(channel, period));
    } catch (err) {
      setError(errText(err));
    } finally {
      setLoading(false);
    }
  }, [adapter, channel, period]);

  useEffect(() => {
    load();
  }, [load]);

  const openRates = async () => {
    try {
      setRates(await adapter.rates());
    } catch (err) {
      setError(errText(err));
    }
  };

  const label = channelLabel(channel);
  const unit = channel === "sms" ? "SMS parts" : "Emails";
  const t = report?.total;
  return (
    <>
      <div className="sa-wa-bar">
        <WaPeriodPicker value={period} onChange={setPeriod} />
        <span className="sa-foot-spacer" />
        {channel === "sms" && (
          <button type="button" className="sa-btn" onClick={() => setShowTemplates(true)}>
            Templates
          </button>
        )}
        <button type="button" className="sa-btn" onClick={openRates}>
          Rates
        </button>
      </div>

      {error && <p className="sa-error">{error}</p>}

      <div className="sa-cards">
        <Stat label={`${label} sent · ${periodLabel(period)}`} value={count(t?.sent ?? 0)} />
        <Stat label="Free given" value={count(t?.free ?? 0)} />
        <Stat label={`${unit} to invoice`} value={count(t?.to_invoice ?? 0)} />
        <Stat label="We paid MSG91" value={inr(t?.cost ?? 0)} />
        <Stat label="To invoice" value={inr(t?.amount ?? 0)} />
      </div>

      <div className="sa-table-wrap sa-table-wrap-fit" style={{ maxHeight: "none" }}>
        <table className="sa-table">
          <thead>
            <tr>
              <th>Business</th>
              <th className="num">Sent</th>
              {channel === "sms" && <th className="num">Parts</th>}
              <th className="num">Free</th>
              <th className="num">To invoice</th>
              <th className="num">We paid MSG91</th>
              <th className="num">Amount</th>
              <th className="num">Failed</th>
            </tr>
          </thead>
          <tbody>
            {loading && !report ? (
              <tr>
                <td colSpan={8} className="sa-empty">Loading…</td>
              </tr>
            ) : !report || report.items.length === 0 ? (
              <tr>
                <td colSpan={8} className="sa-empty">No {label} in {periodLabel(period)}.</td>
              </tr>
            ) : (
              report.items.map((u) => <UsageRow key={u.business_id} u={u} sms={channel === "sms"} {...rowProps(u.business_id, onOpenBusiness)} />)
            )}
          </tbody>
          {report && report.items.length > 0 && t && (
            <tfoot>
              <UsageRow u={{ ...t, name: "Total" }} sms={channel === "sms"} />
            </tfoot>
          )}
        </table>
      </div>

      {rates && <NotifyRatesModal adapter={adapter} rates={rates.rates} status={rates.status} onClose={() => setRates(null)} onDone={load} />}
      {showTemplates && <SmsTemplatesModal adapter={adapter} onClose={() => setShowTemplates(false)} />}
    </>
  );
}

function UsageRow({ u, sms, ...rest }: { u: NtUsage; sms: boolean } & HTMLAttributes<HTMLTableRowElement>) {
  return (
    <tr {...rest}>
      <td>{u.name || `#${u.business_id}`}</td>
      <td className="num">{count(u.sent)}</td>
      {sms && <td className="num">{count(u.units)}</td>}
      <td className="num">{count(u.free)}</td>
      <td className="num">{count(u.to_invoice)}</td>
      <td className="num">{inr(u.cost)}</td>
      <td className="num">{inr(u.amount)}</td>
      <td className="num">{u.failed ? count(u.failed) : "—"}</td>
    </tr>
  );
}

function AllUsage({ adapter, onOpenBusiness }: { adapter: NotifyAdapter; onOpenBusiness?: (id: number) => void }) {
  const [period, setPeriod] = useState<WaPeriod>(thisMonth);
  const [report, setReport] = useState<NtAllReport | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    let live = true;
    setLoading(true);
    setError(null);
    adapter
      .usageAll(period)
      .then((r) => live && setReport(r))
      .catch((err) => live && setError(errText(err)))
      .finally(() => live && setLoading(false));
    return () => {
      live = false;
    };
  }, [adapter, period]);

  const t = report?.total;
  const amt = (u: NtUsage | undefined) => (u && u.sent ? inr(u.amount) : "—");
  return (
    <>
      <div className="sa-wa-bar">
        <WaPeriodPicker value={period} onChange={setPeriod} />
      </div>

      {error && <p className="sa-error">{error}</p>}

      <div className="sa-cards">
        <Stat label={`Messages sent · ${periodLabel(period)}`} value={count(t?.sent ?? 0)} />
        <Stat label="WhatsApp to invoice" value={inr(t?.channels.whatsapp?.amount ?? 0)} />
        <Stat label="SMS to invoice" value={inr(t?.channels.sms?.amount ?? 0)} />
        <Stat label="Email to invoice" value={inr(t?.channels.email?.amount ?? 0)} />
        <Stat label="We paid" value={inr(t?.cost ?? 0)} />
        <Stat label="To invoice" value={inr(t?.amount ?? 0)} />
      </div>

      <div className="sa-table-wrap sa-table-wrap-fit" style={{ maxHeight: "none" }}>
        <table className="sa-table">
          <thead>
            <tr>
              <th>Business</th>
              <th className="num">Sent</th>
              <th className="num">WhatsApp</th>
              <th className="num">SMS</th>
              <th className="num">Email</th>
              <th className="num">We paid</th>
              <th className="num">To invoice</th>
            </tr>
          </thead>
          <tbody>
            {loading && !report ? (
              <tr>
                <td colSpan={7} className="sa-empty">Loading…</td>
              </tr>
            ) : !report || report.items.length === 0 ? (
              <tr>
                <td colSpan={7} className="sa-empty">No messages in {periodLabel(period)}.</td>
              </tr>
            ) : (
              report.items.map((r) => (
                <tr key={r.business_id} {...rowProps(r.business_id, onOpenBusiness)}>
                  <td>{r.name || `#${r.business_id}`}</td>
                  <td className="num">{count(r.sent)}</td>
                  <td className="num">{amt(r.channels.whatsapp)}</td>
                  <td className="num">{amt(r.channels.sms)}</td>
                  <td className="num">{amt(r.channels.email)}</td>
                  <td className="num">{inr(r.cost)}</td>
                  <td className="num">{inr(r.amount)}</td>
                </tr>
              ))
            )}
          </tbody>
          {report && report.items.length > 0 && t && (
            <tfoot>
              <tr>
                <td>Total</td>
                <td className="num">{count(t.sent)}</td>
                <td className="num">{amt(t.channels.whatsapp)}</td>
                <td className="num">{amt(t.channels.sms)}</td>
                <td className="num">{amt(t.channels.email)}</td>
                <td className="num">{inr(t.cost)}</td>
                <td className="num">{inr(t.amount)}</td>
              </tr>
            </tfoot>
          )}
        </table>
      </div>
    </>
  );
}
