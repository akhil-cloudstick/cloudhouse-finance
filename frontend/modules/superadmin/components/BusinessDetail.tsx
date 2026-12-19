"use client";

import { useEffect, useState } from "react";
import { DesktopReleaseModal } from "@/modules/superadmin/components/DesktopReleaseModal";
import { DesktopReleaseHistory } from "@/modules/superadmin/components/DesktopReleaseHistory";
import { createPortal } from "react-dom";
import { getAdminLogin, getBusinessOverview } from "@/modules/superadmin/services/superadminService";
import { type AdminLogin, type Business, type BusinessOverview, type Tier } from "@/modules/superadmin/types/superadmin-types";
import { DEFAULT_BRAND_COLOR } from "@/modules/superadmin/kit/config/theme";
import { SuperAdminIcon } from "@/modules/superadmin/kit/components/SuperAdminIcon";
import { GrantChips } from "@/modules/superadmin/kit/components/GrantChips";
import { DetailTabs } from "@/modules/superadmin/kit/components/DetailTabs";
import { WhatsAppBusinessPanel } from "@/modules/superadmin/kit/components/WhatsAppBusinessPanel";
import { whatsappAdapter } from "@/modules/superadmin/services/whatsappService";
import { notifyAdapter } from "@/modules/superadmin/services/notifyService";
import { NotifyBusinessPanel } from "@/modules/superadmin/kit/components/NotifyBusinessPanel";
import { ActionMenu, type ActionItem } from "@/modules/superadmin/kit/components/ActionMenu";
import { BackButton } from "@/modules/superadmin/kit/components/BackButton";
import { ActivityTable } from "@/modules/superadmin/kit/components/ActivityTable";
import { DetailIdentity } from "@/modules/superadmin/kit/components/DetailIdentity";
import { DemoExpiryChip } from "@/modules/superadmin/kit/components/DemoControls";
import { Stat } from "@/modules/superadmin/kit/components/Stat";
import { SignInCodeLine } from "@/modules/superadmin/kit/components/SignInCodeLine";
import { BrandSwatches } from "@/modules/superadmin/kit/components/BrandSwatches";
import { ExpiryModal } from "@/modules/superadmin/components/ExpiryModal";
import { LoginAsModal } from "@/modules/superadmin/components/LoginAsModal";
import { formatDate, formatINR, quotaText, MODULE_LABELS, LANGUAGE_LABELS } from "@/modules/superadmin/utils/dashboardHelpers";

function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  if (n < 1024 * 1024 * 1024) return `${(n / (1024 * 1024)).toFixed(1)} MB`;
  return `${(n / (1024 * 1024 * 1024)).toFixed(2)} GB`;
}
/* ---------------------------------------------------------------------------
 * Business detail page — opened by clicking a row in the business list.
 *
 * The same layout and rows as every product console: stats, Current plan and
 * Business details (the same keys in every product, then this product's own),
 * the Desktop app card (versions, Rebuild, sign-in code) and, outside the ERP,
 * the recent admin actions. Payments are the ERP's invoices, not shown here.
 * One overview call (GET /superadmin/businesses/:id/overview) supplies the page.
 * ------------------------------------------------------------------------- */

type ActKind = "suspend" | "reactivate" | "tier" | "delete";
type BusinessDetailProps = {
  id: number;
  version: number;
  tiers: Tier[];
  onBack: () => void;
  /* Where the back/actions toolbar renders (above the page's summary cards);
     null until that element mounts, when it renders inline instead. */
  toolbarSlot: HTMLElement | null;
  onEdit: (b: Business) => void;
  onAct: (b: Business, kind: ActKind, activeBranches?: number) => void;
  onChanged: () => void;
  signInLink: (b: Business) => string;
  onCopyLink: (b: Business) => void;
  /* Code of the business whose link was just copied, to flash "Copied". */
  copied: string | null;
  /* ERP: the host page has its own single back button and title row. */
  hideBack?: boolean;
  /* ERP: minimal layout — no title panel (the page header shows the name and
     sign-in link) and no "recent activity" (the Activity log tab has it all).
     Every action stays. */
  compact?: boolean;
  /* A demo business: its Extend / Convert actions sit in the Actions menu. */
  demo?: { isDemo: boolean; expiresAt: string | null; onExtend: () => void; onConvert: () => void } | undefined;
};

export function BusinessDetail({
  id,
  version,
  tiers,
  onBack,
  toolbarSlot,
  onEdit,
  onAct,
  onChanged,
  signInLink,
  onCopyLink,
  copied,
  hideBack,
  compact,
  demo,
}: BusinessDetailProps) {
  const [data, setData] = useState<BusinessOverview | null>(null);
  const [tab, setTab] = useState<"overview" | "activity" | "whatsapp" | "messaging">("overview");
  const [error, setError] = useState<string | null>(null);
  const [admin, setAdmin] = useState<AdminLogin | null>(null);
  const [editingExpiry, setEditingExpiry] = useState(false);
  const [rebuilding, setRebuilding] = useState(false);
  const [historyRefresh, setHistoryRefresh] = useState(0);
  const [loggingInAs, setLoggingInAs] = useState(false);

  useEffect(() => {
    let live = true;
    getBusinessOverview(id)
      .then((d) => {
        if (!live) return;
        setData(d);
        setError(null);
      })
      .catch((err) => {
        if (live) setError(err instanceof Error ? err.message : "Could not load this business.");
      });
    // The owner's login (its admin) for the Business details card; the card shows "—" if it can't be read.
    getAdminLogin(id).then(
      (a) => live && setAdmin(a),
      () => live && setAdmin(null),
    );
    return () => {
      live = false;
    };
  }, [id, version]);

  const placeToolbar = (bar: React.ReactNode) => (toolbarSlot ? createPortal(bar, toolbarSlot) : bar);
  const backButton = hideBack ? null : (
    <BackButton label="All businesses" onClick={onBack} />
  );

  if (error) {
    return (
      <>
        {placeToolbar(<div className="sa-toolbar sa-detail-toolbar">{backButton}</div>)}
        <p className="sa-error">{error}</p>
      </>
    );
  }
  if (!data)
    return (
      <>
        {placeToolbar(<div className="sa-toolbar sa-detail-toolbar">{backButton}</div>)}
        <p className="sa-empty">Loading…</p>
      </>
    );

  const { business: b, usage: u } = data;
  const plan = tiers.find((t) => t.id === b.tierId) ?? b.tier;
  const atLimit = !u.unlimited && u.branches >= u.branchQuota;
  const expired = b.subscriptionExpiresAt ? new Date(b.subscriptionExpiresAt) < new Date() : false;

  return (
    <div className="sa-detail">
      {placeToolbar(
      <div className="sa-toolbar sa-detail-toolbar">
        {backButton}
        {!compact && (
          <DetailIdentity
            logoUrl={b.logoUrl}
            color={b.brandColor}
            name={b.name}
            code={b.code}
            status={b.status}
            signInUrl={signInLink(b)}
            onCopy={() => onCopyLink(b)}
            copied={copied === b.code}
          />
        )}
        <span className="sa-foot-spacer" />
        {demo?.isDemo && (
          <>
            <span className="sa-chip">Demo</span>
            <DemoExpiryChip expiresAt={demo.expiresAt} />
          </>
        )}
        <button className="sa-btn primary" onClick={() => setLoggingInAs(true)}>
          Login as…
        </button>
        <button className="sa-btn" onClick={() => onEdit(b)}>
          Edit details
        </button>
        <ActionMenu
          items={
            [
              { label: "Change plan", onClick: () => onAct(b, "tier", u.branches) },
              ...(demo?.isDemo
                ? [
                    { label: "Extend demo", onClick: demo.onExtend },
                    { label: "Convert to production", onClick: demo.onConvert, tone: "primary" as const },
                  ]
                : []),
              {
                label: b.status === "suspended" ? "Reactivate" : "Suspend",
                onClick: () => onAct(b, b.status === "suspended" ? "reactivate" : "suspend"),
              },
              { label: "Delete", onClick: () => onAct(b, "delete"), tone: "danger" as const, divider: true },
            ] satisfies ActionItem[]
          }
        />
      </div>,
      )}

      {loggingInAs && (
        <LoginAsModal business={b} onClose={() => setLoggingInAs(false)} onDone={onChanged} />
      )}

      {rebuilding && (
        <DesktopReleaseModal
          tenant={{ code: b.code, name: b.name }}
          onClose={() => setRebuilding(false)}
          onDone={() => setHistoryRefresh((n) => n + 1)}
        />
      )}


      {!compact && (
        <DetailTabs
          tabs={[
            { id: "overview", label: "Overview" },
            { id: "activity", label: "Activity log" },
            { id: "whatsapp", label: "WhatsApp" },
            { id: "messaging", label: "SMS & email" },
          ]}
          active={tab}
          onChange={(id) => setTab(id as "overview" | "activity" | "whatsapp" | "messaging")}
        />
      )}

      {(compact || tab === "overview") && (
      <>
      <section className="sa-cards sa-detail-stats">
        <Stat
          label="Branches"
          value={u.unlimited ? `${u.branches}` : `${u.branches} / ${u.branchQuota}`}
          sub={u.unlimited ? "Unlimited plan" : atLimit ? "At plan limit" : `${u.branchQuota - u.branches} left on plan`}
          tone={atLimit ? "amber" : "violet"}
        />
        <Stat label="Staff" value={u.employees} />
        <Stat label="Customers" value={u.customers} />
        <Stat label="Gold loans" value={u.loansActive} sub={`open · ${u.loansTotal} total`} />
        <Stat label="Outstanding principal" value={formatINR(u.outstandingPrincipal)} sub="open gold loans" />
        <Stat label="Personal loans" value={u.personalLoansActive} sub="active" />
        <Stat label="Investments" value={u.investmentsActive} sub="active" />
        <Stat label="Files" value={u.files} sub={formatBytes(u.storageBytes)} />
      </section>

      <div className="sa-detail-grid">
        <section className="sa-panel">
          <h3>Current plan</h3>
          <dl className="sa-kv">
            <dt>Plan</dt>
            <dd>
              {plan ? plan.name : `#${b.tierId}`}{" "}
              <button type="button" className="sa-link-btn" onClick={() => onAct(b, "tier", u.branches)}>
                Change
              </button>
            </dd>
            <dt>Price</dt>
            <dd>{plan && plan.priceInPaise > 0 ? `${formatINR(plan.priceInPaise / 100)} / month` : "Not billed"}</dd>
            <dt>Renews / expires</dt>
            <dd style={{ color: expired ? "var(--sa-red)" : undefined }}>
              {formatDate(b.subscriptionExpiresAt)}
              {expired && " (expired)"}{" "}
              <button type="button" className="sa-link-btn" onClick={() => setEditingExpiry(true)}>
                Change
              </button>
            </dd>
            {b.gracePeriodEndsAt && (
              <>
                <dt>Grace period ends</dt>
                <dd>{formatDate(b.gracePeriodEndsAt)}</dd>
              </>
            )}
            <dt>Branch allowance</dt>
            <dd>{quotaText(u.branchQuota)}</dd>
            <dt>Branch setup</dt>
            <dd>{b.singleBranch ? "Single branch (Head Office only)" : "Multiple branches"}</dd>
            {b.policy === "kml" && (
              <>
                <dt>Terms &amp; conditions</dt>
                <dd>{b.longTerms ? "Long terms (full numbered terms)" : "Standard declaration"}</dd>
              </>
            )}
            <dt>Last activity</dt>
            <dd>{u.lastActivityAt ? new Date(u.lastActivityAt).toLocaleString("en-IN") : "—"}</dd>
          </dl>
        </section>

        <section className="sa-panel">
          <h3>Business details</h3>
          <dl className="sa-kv">
            <dt>Legal name</dt>
            <dd>{b.legalName || b.name}</dd>
            <dt>Short name</dt>
            <dd>{b.shortName || "—"}</dd>
            <dt>Owner login</dt>
            <dd>{admin?.username || "—"}</dd>
            <dt>Contact</dt>
            <dd>{admin?.name || "—"}</dd>
            <dt>Phone</dt>
            <dd>{b.contactPhone || admin?.phone || "—"}</dd>
            <dt>Country</dt>
            <dd>India</dd>
            <dt>Address</dt>
            <dd>{b.addressLine || "—"}</dd>
            <dt>Brand colours</dt>
            <dd>
              <BrandSwatches colors={[b.brandColor, b.secondaryColor]} />
            </dd>
            <dt>Modules</dt>
            <dd>
              <GrantChips values={b.modules} labels={MODULE_LABELS} emptyLabel="none" />{" "}
              <button type="button" className="sa-link-btn" onClick={() => onEdit(b)}>
                Change
              </button>
            </dd>
            <dt>Created</dt>
            <dd>{formatDate(b.createdAt)}</dd>
            <dt>Languages</dt>
            <dd>
              <GrantChips values={b.languages} labels={LANGUAGE_LABELS} emptyLabel="English" />
            </dd>
            <dt>Registration no.</dt>
            <dd>{b.kmlRegNo || "—"}</dd>
            <dt>Document policy</dt>
            <dd>{(b.policy || "kml").toUpperCase()}</dd>
          </dl>
        </section>
      </div>

      <section className="sa-panel">
        <DesktopReleaseHistory tenantCode={b.code} refreshKey={historyRefresh} onRebuild={() => setRebuilding(true)}>
          <SignInCodeLine code={b.code} />
        </DesktopReleaseHistory>
      </section>

      </>
      )}

      {!compact && tab === "whatsapp" && <WhatsAppBusinessPanel adapter={whatsappAdapter} businessId={b.id} name={b.name} />}
      {!compact && tab === "messaging" && <NotifyBusinessPanel adapter={notifyAdapter} businessId={b.id} name={b.name} />}

      {!compact && tab === "activity" && (
        <ActivityTable
          rows={data.recentActivity.map((a) => ({
            id: a.id,
            createdAt: a.createdAt,
            actor: a.actorName,
            action: a.action,
            detail: a.detail,
            reason: a.reason,
          }))}
          emptyText="No actions logged for this business yet."
        />
      )}

      {editingExpiry && (
        <ExpiryModal
          business={b}
          onClose={() => setEditingExpiry(false)}
          onDone={() => {
            setEditingExpiry(false);
            onChanged();
          }}
        />
      )}
    </div>
  );
}
