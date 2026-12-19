"use client";

import { useEffect, useState, useCallback } from "react";
import { TruncText } from "@/common/components/ui/TruncText";
import { useRouter } from "next/navigation";
import "@/modules/superadmin/kit/styles/superadmin.css";
import "@/modules/superadmin/styles/superadmin.css";
import { listBusinesses, listTiers, listAuditLog, getCatalogue, SuperAdminApiError, getDevToolsPin, setDevToolsPin } from "@/modules/superadmin/services/superadminService";
import { type Business, type Tier, type AuditLogEntry, type Catalogue } from "@/modules/superadmin/types/superadmin-types";
import { clearSuperAdminSession, readSuperAdminToken, readSuperAdminUser } from "@/modules/superadmin/services/superadminSession";
import { tenantLoginLink } from "@/modules/superadmin/services/tenantLink";
import { VENDOR } from "@/modules/superadmin/config/brand";
import { goToSuperAdmin } from "@/modules/superadmin/services/superadminNav";
import { DEFAULT_BRAND_COLOR } from "@/modules/superadmin/config/theme";
import { SuperAdminIcon } from "@/modules/superadmin/kit/components/SuperAdminIcon";
import { GrantChips } from "@/modules/superadmin/kit/components/GrantChips";
import { BusinessMark } from "@/modules/superadmin/kit/components/BusinessMark";
import { ActivityTable } from "@/modules/superadmin/kit/components/ActivityTable";
import { NotifyUsage } from "@/modules/superadmin/kit/components/NotifyUsage";
import { whatsappAdapter } from "@/modules/superadmin/services/whatsappService";
import { notifyAdapter } from "@/modules/superadmin/services/notifyService";
import { BusinessActionModal } from "@/modules/superadmin/components/BusinessActionModal";
import { DesktopReleaseModal } from "@/modules/superadmin/components/DesktopReleaseModal";
import { TierPriceModal } from "@/modules/superadmin/components/TierPriceModal";
import { TierDeleteModal, TierPlanModal } from "@/modules/superadmin/components/TierPlanModal";
import { BusinessDetail } from "@/modules/superadmin/components/BusinessDetail";
import { BusinessWizard } from "@/modules/superadmin/components/BusinessWizard";
import { ConvertDemoDialog, DemoPeriodDialog, ExtendDemoDialog, isDemo, loadDefaultDays } from "@/modules/superadmin/components/DemoDialogs";
import { BusinessModeTabs, DemoExpiryChip, splitByMode } from "@/modules/superadmin/kit/components/DemoControls";
import { generateDemoCode, type AccessMode } from "@/modules/superadmin/kit/common/demo";
import { DevToolsPinModal, type DevToolsPinAdapter } from "@/modules/superadmin/kit/components/DevToolsPinModal";
import type { IconName, StepId } from "@/modules/superadmin/types/dashboard-types";
import { formatDate, formatINR, quotaText, LANGUAGE_LABELS } from "@/modules/superadmin/utils/dashboardHelpers";

// Gold Finance's DevTools PIN in the shared PIN window (the same settings as the ERP console).
const GOLD_PIN: DevToolsPinAdapter = { load: getDevToolsPin, save: setDevToolsPin, pattern: /^\d{4,6}$/, rule: "4-6 digits", maxLength: 6, needsReason: true };

type Tab = "businesses" | "tiers" | "whatsapp" | "audit";

/* The sidebar's nav model, grouped the way the ERP staff panel groups its
 * own: a short uppercase section label over a handful of icon-led rows.
 *
 * These are VIEWS, not routes — selecting one sets the `tab` state the
 * console already used for its tab strip. Kept as state rather than promoted
 * to real routes because the auth guard, the data loads and the modals all
 * hang off this single page; turning them into routes is a separate change
 * with no visible benefit here.
 *
 * `title`/`subtitle` feed the topbar, so each view names itself in one place
 * instead of the heading drifting from the content under it. */
const NAV: { group: string; items: { id: Tab; label: string; icon: IconName; title: string; subtitle: string }[] }[] = [
  {
    group: "Main Navigation",
    items: [
      {
        id: "businesses",
        label: "Businesses",
        icon: "building",
        title: "Businesses",
        subtitle: "Every tenancy on the platform, and what each is entitled to.",
      },
      {
        id: "tiers",
        label: "Plans & Tiers",
        icon: "layers",
        title: "Plans & Tiers",
        subtitle: "Subscription tiers and the price each one bills at.",
      },
      {
        id: "whatsapp",
        label: "Messaging",
        icon: "bell",
        title: "Messaging",
        subtitle: "WhatsApp, SMS and email each business sent, and what to invoice.",
      },
    ],
  },
  {
    group: "Audit",
    items: [
      {
        id: "audit",
        label: "Audit Log",
        icon: "clipboard",
        title: "Audit Log",
        subtitle: "Every vendor action, who took it and why.",
      },
    ],
  },
];

/* The console described in the multi-tenancy plan's Step 7/Section 5:
 * analytics header, tabs, cards and modals rather than deep navigation.
 *
 * Scope now covers Businesses + Tiers + quota + Audit, plus each business's
 * BRANDING and ENTITLEMENTS — its logo, primary colour, legal particulars,
 * deployment URL, optional modules and document languages. Deliberately
 * still nothing from Sessions/force-logout, which remains its own step.
 *
 * The Tiers tab's "Set price" (Step 10) is the one piece of billing that
 * lives here: pricing is the vendor's decision, not a tenant's — everything
 * else about a business's own subscription lives on that business's own
 * Billing screen (modules/billing). */
// Case-insensitive match of a search box against any of a row's text fields.
function matches(q: string, ...fields: (string | null | undefined)[]) {
  const needle = q.trim().toLowerCase();
  return !needle || fields.some((f) => (f ?? "").toLowerCase().includes(needle));
}

export default function SuperAdminDashboardPage() {
  const router = useRouter();
  const [tab, setTab] = useState<Tab>("businesses");
  const [bizQ, setBizQ] = useState("");
  const [auditQ, setAuditQ] = useState("");
  const [businesses, setBusinesses] = useState<Business[] | null>(null);
  const [tiers, setTiers] = useState<Tier[] | null>(null);
  const [auditLog, setAuditLog] = useState<AuditLogEntry[] | null>(null);
  const [catalogue, setCatalogue] = useState<Catalogue | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  /* One piece of state for the create/edit wizard. `business: null` means
   * create; `openAt` is the step to land on, so "Branding" on a row opens
   * the wizard already on that step instead of making the operator page
   * through the profile fields first. */
  const [wizard, setWizard] = useState<{ business: Business | null; openAt: StepId; demo?: { days: number; code: string } | undefined } | null>(null);
  // Production / Demo: the list's two tabs and the demo dialogs.
  const [mode, setMode] = useState<AccessMode>("production");
  const [demoPeriodOpen, setDemoPeriodOpen] = useState(false);
  const [extending, setExtending] = useState<Business | null>(null);
  const [converting, setConverting] = useState<Business | null>(null);
  // Which business's sign-in link was just copied, to flash "Copied" on that
  // row's button only — briefly, and reset by itself so a stale "Copied"
  // never survives past the next click elsewhere.
  const [copiedCode, setCopiedCode] = useState<string | null>(null);
  const [actingOn, setActingOn] = useState<{
    business: Business;
    kind: "suspend" | "reactivate" | "tier" | "delete";
  } | null>(
    null
  );
  const [pricingTier, setPricingTier] = useState<Tier | null>(null);
  // The plan dialog: { tier: null } creates a plan, { tier } edits it. Plans are shared with the CloudHouse ERP.
  const [planDialog, setPlanDialog] = useState<{ tier: Tier | null } | null>(null);
  const [deletingTier, setDeletingTier] = useState<Tier | null>(null);
  const [devToolsPinOpen, setDevToolsPinOpen] = useState(false);
  const [rebuildingAll, setRebuildingAll] = useState(false);
  const [user, setUser] = useState<ReturnType<typeof readSuperAdminUser>>(null);
  /* The business whose detail page is open, or null for the list. Bumping
   * detailVersion makes the open detail page refetch after any action. */
  const [detailId, setDetailId] = useState<number | null>(null);
  const [detailBar, setDetailBar] = useState<HTMLDivElement | null>(null);
  const [detailVersion, setDetailVersion] = useState(0);
  const [detailBranches, setDetailBranches] = useState<number | undefined>(undefined);

  const reload = useCallback(async () => {
    setLoadError(null);
    try {
      const [b, t, a, c] = await Promise.all([listBusinesses(), listTiers(), listAuditLog(), getCatalogue()]);
      setBusinesses(b);
      setTiers(t);
      setAuditLog(a);
      setCatalogue(c);
    } catch (err) {
      if (err instanceof SuperAdminApiError && err.status === 401) {
        clearSuperAdminSession();
        goToSuperAdmin(router, "/login");
        return;
      }
      setLoadError(err instanceof Error ? err.message : "Could not load the console.");
    }
  }, [router]);

  // Every modal's onDone: refresh the list AND any open detail page.
  const afterAction = useCallback(() => {
    void reload();
    setDetailVersion((v) => v + 1);
  }, [reload]);

  useEffect(() => {
    if (!readSuperAdminToken()) {
      goToSuperAdmin(router, "/login");
      return;
    }
    setUser(readSuperAdminUser());
    void reload();
  }, [reload, router]);

  function handleLogout() {
    clearSuperAdminSession();
    goToSuperAdmin(router, "/login");
  }

  const split = splitByMode(businesses ?? [], (b) => ({ isDemo: isDemo(b), expiresAt: b.demo_expires_at ?? null }));
  const inTab = mode === "demo" ? split.demo : split.production;
  const detailBusiness = detailId !== null ? businesses?.find((b) => b.id === detailId) ?? null : null;

  // "+ New demo" opens the same create form as a normal business: the sign-in code starts as a random one and the
  // period as the default from "Demo period"; both are edited in the form.
  const openNewDemo = async () => {
    const days = await loadDefaultDays().then((s) => s.defaultDays).catch(() => 7);
    setWizard({ business: null, openAt: "profile", demo: { days, code: generateDemoCode() } });
  };

  const tierName = (id: number) => tiers?.find((t) => t.id === id)?.name ?? `#${id}`;

  // The link an operator hands a business. Built from where this console is
  // running (see tenantLoginLink), NOT from the saved appUrl — that value
  // pins the link to one old domain and breaks locally or after a move.
  const businessSignInLink = (b: Business) => tenantLoginLink(b.code);

  async function copySignInLink(b: Business) {
    const link = businessSignInLink(b);
    try {
      await navigator.clipboard.writeText(link);
    } catch {
      // Clipboard access can be denied (insecure context, blocked
      // permission) — fall back to a manual-copy prompt rather than leaving
      // the operator thinking the click did nothing.
      window.prompt("Copy this link:", link);
      return;
    }
    setCopiedCode(b.code);
    setTimeout(() => setCopiedCode((c) => (c === b.code ? null : c)), 1500);
  }

  /* The nav entry for the open view, which supplies the topbar's title and
   * subtitle. Falls back to the first entry so the header is never blank. */
  const current = NAV.flatMap((g) => g.items).find((i) => i.id === tab) ?? NAV[0].items[0];

  return (
    <div className="sa-shell">
      <aside className="sa-side">
        <div className="sa-side-brand">
          {/* The vendor's own mark. Never BrandLogo — that resolves the
            * signed-in TENANT's logo, and this console must look the same
            * whichever businesses it is managing. */}
          <img src={VENDOR.markSrc} alt="" />
          <span className="sa-wordmark">
            <b>{VENDOR.shortName}</b>
            <span>{VENDOR.product}</span>
          </span>
        </div>

        <nav className="sa-nav">
          {NAV.map((group) => (
            <div className="sa-nav-group" key={group.group}>
              <p className="sa-nav-label">{group.group}</p>
              {group.items.map((item) => (
                <button
                  key={item.id}
                  type="button"
                  className={`sa-nav-item${tab === item.id ? " active" : ""}`}
                  aria-current={tab === item.id ? "page" : undefined}
                  onClick={() => setTab(item.id)}
                >
                  <SuperAdminIcon name={item.icon} />
                  {item.label}
                </button>
              ))}
            </div>
          ))}

          <div className="sa-nav-group">
            <p className="sa-nav-label">Quick Actions</p>
            <button
              type="button"
              className="sa-nav-item"
              onClick={() => setWizard({ business: null, openAt: "profile" })}
            >
              <SuperAdminIcon name="building" />
              New Business
            </button>
          </div>
        </nav>

        <div className="sa-side-foot">{VENDOR.name}</div>
      </aside>

      <div className="sa-main">
        <header className="sa-topbar">
          <div className="sa-topbar-head">
            <h1>{current.title}</h1>
            <p>{current.subtitle}</p>
          </div>
          <div className="sa-topbar-right">
            {/* Presentational only, and deliberately so: the console has no
              * notification feed and no dark theme to switch to. They are
              * here because the ERP shell this matches has them in the same
              * slot, and leaving the corner empty made the two products look
              * unrelated. Disabled rather than clickable-but-inert, so the
              * chrome never promises something it cannot do. */}
            <button className="sa-icon-btn" type="button" disabled aria-hidden="true" tabIndex={-1}>
              <SuperAdminIcon name="bell" />
            </button>
            <button className="sa-icon-btn" type="button" disabled aria-hidden="true" tabIndex={-1}>
              <SuperAdminIcon name="sun" />
            </button>
            <div className="sa-topbar-user">
              <span className="sa-avatar">
                <SuperAdminIcon name="user" />
              </span>
              {user && <span className="sa-topbar-name">{user.name}</span>}
            </div>
            <button className="sa-btn" onClick={handleLogout}>
              Sign out
            </button>
          </div>
        </header>

        {/* A business's detail toolbar (back + actions) is portaled here, so it
            sits above the summary cards rather than under them. */}
        {tab === "businesses" && detailId !== null && <div ref={setDetailBar} className="sa-detail-bar" />}

        {!(tab === "businesses" && detailId !== null) && (
        <div className="sa-cards">
          <div className="sa-card">
            <span className="sa-card-icon violet">
              <SuperAdminIcon name="building" />
            </span>
            <div>
              <div className="sa-card-value">{businesses?.length ?? "—"}</div>
              <div className="sa-card-label">Businesses</div>
            </div>
          </div>
          <div className="sa-card">
            <span className="sa-card-icon green">
              <SuperAdminIcon name="building" />
            </span>
            <div>
              <div className="sa-card-value">{businesses?.filter((b) => b.status === "active").length ?? "—"}</div>
              <div className="sa-card-label">Active</div>
            </div>
          </div>
          <div className="sa-card">
            <span className="sa-card-icon amber">
              <SuperAdminIcon name="building" />
            </span>
            <div>
              <div className="sa-card-value">{businesses?.filter((b) => b.status === "suspended").length ?? "—"}</div>
              <div className="sa-card-label">Suspended</div>
            </div>
          </div>
          <div className="sa-card">
            <span className="sa-card-icon blue">
              <SuperAdminIcon name="layers" />
            </span>
            <div>
              <div className="sa-card-value">{tiers?.length ?? "—"}</div>
              <div className="sa-card-label">Plans</div>
            </div>
          </div>
        </div>
        )}

        <div className="sa-content">
          {loadError && <p className="sa-error">{loadError}</p>}

          {tab === "businesses" && detailId !== null && tiers && (
            <BusinessDetail
              id={detailId}
              version={detailVersion}
              tiers={tiers}
              onBack={() => setDetailId(null)}
              toolbarSlot={detailBar}
              onEdit={(b) => setWizard({ business: b, openAt: "profile" })}
              onAct={(b, kind, activeBranches) => {
                setDetailBranches(activeBranches);
                setActingOn({ business: b, kind });
              }}
              onChanged={afterAction}
              signInLink={businessSignInLink}
              onCopyLink={copySignInLink}
              copied={copiedCode}
              demo={
                detailBusiness
                  ? {
                      isDemo: isDemo(detailBusiness),
                      expiresAt: detailBusiness.demo_expires_at ?? null,
                      onExtend: () => setExtending(detailBusiness),
                      onConvert: () => setConverting(detailBusiness),
                    }
                  : undefined
              }
            />
          )}

          {tab === "businesses" && detailId === null && (
            <>
              <div className="sa-toolbar">
                <input
                  className="sa-search"
                  placeholder="Search businesses…"
                  title="Searches: business name, legal name, code, URL, plan, status"
                  value={bizQ}
                  onChange={(e) => setBizQ(e.target.value)}
                />
                <button className="sa-btn" onClick={() => setDevToolsPinOpen(true)}>
                  DevTools PIN
                </button>
                <button className="sa-btn" onClick={() => setDemoPeriodOpen(true)}>
                  Demo period
                </button>
                <button className="sa-btn" onClick={() => setRebuildingAll(true)}>
                  Rebuild all
                </button>
                {mode === "demo" ? (
                  <button className="sa-btn primary" onClick={openNewDemo}>
                    + New demo
                  </button>
                ) : (
                  <button className="sa-btn primary" onClick={() => setWizard({ business: null, openAt: "profile" })}>
                    + New business
                  </button>
                )}
              </div>
              {businesses !== null && (
                <div style={{ margin: "12px 0" }}>
                  <BusinessModeTabs value={mode} onChange={setMode} production={split.production.length} demo={split.demo.length} />
                </div>
              )}

              {rebuildingAll && <DesktopReleaseModal onClose={() => setRebuildingAll(false)} />}
              {businesses === null ? (
                <p className="sa-empty">Loading…</p>
              ) : inTab.length === 0 ? (
                <p className="sa-empty">{mode === "demo" ? "No demo businesses yet. Use “+ New demo” to start one." : "No businesses yet."}</p>
              ) : (
                <div className="sa-table-wrap sa-table-wrap-fit">
                  <table className="sa-table sa-table-biz">
                    <thead>
                      <tr>
                        <th className="sa-col-biz">Business</th>
                        <th className="sa-col-code">Code</th>
                        <th className="sa-col-url">URL</th>
                        <th className="sa-col-plan">Plan</th>
                        <th className="sa-col-status">Status</th>
                        <th className="sa-col-langs">Languages</th>
                        <th className="sa-col-renewal">{mode === "demo" ? "Demo ends" : "Renewal"}</th>
                        {mode === "demo" && <th>Demo</th>}
                        <th className="sa-col-active">Active</th>
                      </tr>
                    </thead>
                    <tbody>
                      {inTab.filter((b) => matches(bizQ, b.name, b.legalName, b.code, b.appUrl, b.tier?.name, b.status)).map((b) => (
                        <tr
                          key={b.id}
                          className="sa-row-link"
                          title={`Open ${b.name}`}
                          onClick={(e) => {
                            // The row opens the detail page, but its own
                            // buttons, links and toggle keep doing their job.
                            if ((e.target as HTMLElement).closest("button, a, label, input")) return;
                            setDetailId(b.id);
                          }}
                        >
                          <td className="sa-col-biz">
                            <div className="sa-biz">
                              {/* The business's own identity as its staff see
                                * it — a logo when set, otherwise a swatch of
                                * its colour, so a row is recognisable at a
                                * glance even before a logo is uploaded. */}
                              <BusinessMark name={b.name} logoUrl={b.logoUrl} color={b.brandColor} />
                              <span>
                                <span className="sa-biz-name">{b.name}</span>
                                {b.legalName && b.legalName !== b.name && (
                                  <span className="sa-biz-sub">{b.legalName}</span>
                                )}
                              </span>
                            </div>
                          </td>
                          <td className="sa-col-code">
                            <code>{b.code}</code>
                          </td>
                          <td className="sa-col-url">
                            <a className="sa-url" href={businessSignInLink(b)} target="_blank" rel="noreferrer">
                              {businessSignInLink(b).replace(/^https?:\/\//, "")}
                            </a>
                            <div className="sa-signin-row">
                              <button
                                type="button"
                                className="sa-btn"
                                onClick={() => copySignInLink(b)}
                                title={businessSignInLink(b)}
                              >
                                <SuperAdminIcon name="copy" />
                                {copiedCode === b.code ? "Copied" : "Copy sign-in link"}
                              </button>
                              <a
                                className="sa-icon-btn"
                                href={businessSignInLink(b)}
                                target="_blank"
                                rel="noreferrer"
                                title={`Open ${businessSignInLink(b)} in a new tab`}
                              >
                                <SuperAdminIcon name="external" />
                              </a>
                            </div>
                          </td>
                          <td className="sa-col-plan">
                            {b.tier?.name ?? tierName(b.tierId)}
                            <span className="sa-biz-sub">
                              {b.singleBranch ? "Single branch" : quotaText(b.tier?.branchQuota ?? 1)}
                            </span>
                          </td>
                          <td className="sa-col-status">
                            <span className={`sa-chip ${b.status}`}>{b.status}</span>
                          </td>
                          <td className="sa-col-langs">
                            <GrantChips values={b.languages} labels={LANGUAGE_LABELS} emptyLabel="English" />
                          </td>
                          <td className="sa-col-renewal">
                            {mode === "demo" ? (
                              <DemoExpiryChip expiresAt={b.demo_expires_at ?? null} />
                            ) : b.subscriptionExpiresAt ? (
                              <span
                                style={{
                                  color:
                                    new Date(b.subscriptionExpiresAt) < new Date() ? "var(--sa-red)" : undefined,
                                }}
                              >
                                {formatDate(b.subscriptionExpiresAt)}
                              </span>
                            ) : (
                              "—"
                            )}
                            {mode !== "demo" && b.gracePeriodEndsAt && (
                              <span className="sa-chip grace" style={{ marginLeft: 6 }}>
                                grace ends {formatDate(b.gracePeriodEndsAt)}
                              </span>
                            )}
                          </td>
                          {mode === "demo" && (
                            <td className="sa-actions">
                              <button type="button" className="sa-btn" onClick={() => setExtending(b)}>
                                Extend
                              </button>{" "}
                              <button type="button" className="sa-btn primary" onClick={() => setConverting(b)}>
                                Convert
                              </button>
                            </td>
                          )}
                          {/* View, Edit and Delete live on the detail page — the
                            * row itself opens it. Only the quick on/off switch
                            * stays here. */}
                          <td className="sa-actions sa-col-active">
                            <label
                              className="sa-toggle"
                              title={b.status === "suspended" ? "Reactivate business" : "Suspend business"}
                            >
                              <input
                                type="checkbox"
                                checked={b.status !== "suspended"}
                                onChange={() =>
                                  setActingOn({
                                    business: b,
                                    kind: b.status === "suspended" ? "reactivate" : "suspend",
                                  })
                                }
                              />
                              <span className="sa-toggle-track">
                                <span className="sa-toggle-thumb" />
                              </span>
                            </label>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </>
          )}

          {tab === "tiers" && (
            <div className="sa-table-wrap">
              <div className="sa-toolbar">
                <button className="sa-btn primary" onClick={() => setPlanDialog({ tier: null })}>
                  + New plan
                </button>
              </div>
              <table className="sa-table">
                <thead>
                  <tr>
                    <th>Name</th>
                    <th>Branch quota</th>
                    <th>Licence price</th>
                    <th>AMC</th>
                    <th>Monthly price</th>
                    <th>Active</th>
                    <th></th>
                  </tr>
                </thead>
                <tbody>
                  {(tiers ?? []).map((t) => (
                    <tr key={t.id}>
                      <td>
                        {t.name}
                        {/* A change made here that has not reached the ERP yet; the server keeps retrying it. */}
                        {t.sync_state === "pending" && (
                          <span className="sa-biz-sub">
                            <span className="sa-chip grace" title={t.sync_error || "It is sent as soon as the ERP can be reached."}>
                              Waiting to sync with the ERP
                            </span>
                          </span>
                        )}
                      </td>
                      <td>{quotaText(t.branchQuota)}</td>
                      <td>{formatINR((t.license_price_paise ?? 0) / 100)}</td>
                      <td>{formatINR((t.amc_paise ?? 0) / 100)}</td>
                      <td>{t.priceInPaise > 0 ? `₹${(t.priceInPaise / 100).toLocaleString("en-IN")}` : "Not billed"}</td>
                      <td>{t.isActive ? "Yes" : "No"}</td>
                      <td className="sa-actions">
                        <button className="sa-btn" onClick={() => setPlanDialog({ tier: t })}>
                          Edit
                        </button>
                        <button className="sa-btn" onClick={() => setPricingTier(t)}>
                          Set price
                        </button>
                        <button className="sa-btn danger" onClick={() => setDeletingTier(t)}>
                          Delete
                        </button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}

          {tab === "whatsapp" && (
            <NotifyUsage
              adapter={notifyAdapter}
              whatsapp={whatsappAdapter}
              onOpenBusiness={(bid) => {
                setTab("businesses");
                setDetailId(bid);
              }}
            />
          )}

          {tab === "audit" && (
            <div className="sa-table-wrap">
              <div className="sa-toolbar">
                <input
                  className="sa-search"
                  placeholder="Search audit log…"
                  title="Searches: actor, action, business, detail, reason"
                  value={auditQ}
                  onChange={(e) => setAuditQ(e.target.value)}
                />
              </div>
              <ActivityTable
                showBusiness
                rows={(auditLog ?? []).filter((e) => matches(auditQ, e.actorName, e.action, e.tenantName, e.detail, e.reason)).map((e) => ({ id: e.id, createdAt: e.createdAt, actor: e.actorName, action: e.action, business: e.tenantName, detail: e.detail, reason: e.reason }))}
                emptyText="No actions logged yet."
              />
            </div>
          )}

        </div>
      </div>

      {/* ONE wizard for both creating and editing. It used to be three
        * separate modals (create / edit profile / branding), which meant the
        * same fields were declared three times and the create form was a
        * single scroll far longer than the viewport. `business` null means
        * create; otherwise it edits that business, opened at the step the
        * operator clicked. */}
      {wizard && tiers && catalogue && (
        <BusinessWizard
          business={wizard.business}
          openAt={wizard.openAt}
          demo={wizard.demo}
          tiers={tiers}
          catalogue={catalogue}
          onClose={() => setWizard(null)}
          onDone={afterAction}
        />
      )}
      {actingOn && (
        <BusinessActionModal
          business={actingOn.business}
          kind={actingOn.kind}
          tiers={tiers ?? []}
          activeBranches={detailBranches}
          onClose={() => {
            setActingOn(null);
            setDetailBranches(undefined);
          }}
          onDone={() => {
            // A deleted business has no detail page left to show.
            if (actingOn.kind === "delete") setDetailId(null);
            afterAction();
          }}
        />
      )}
      {pricingTier && <TierPriceModal tier={pricingTier} onClose={() => setPricingTier(null)} onDone={afterAction} />}
      {planDialog && <TierPlanModal tier={planDialog.tier} onClose={() => setPlanDialog(null)} onDone={afterAction} />}
      {deletingTier && <TierDeleteModal tier={deletingTier} onClose={() => setDeletingTier(null)} onDone={afterAction} />}
      {devToolsPinOpen && <DevToolsPinModal pin={GOLD_PIN} onClose={() => setDevToolsPinOpen(false)} />}
      {demoPeriodOpen && <DemoPeriodDialog onClose={() => setDemoPeriodOpen(false)} />}
      {extending && <ExtendDemoDialog business={extending} onClose={() => setExtending(null)} onDone={afterAction} />}
      {converting && (
        <ConvertDemoDialog
          business={converting}
          onClose={() => setConverting(null)}
          onDone={() => {
            // The business now belongs on the Production tab; billing is raised by hand in the ERP.
            setMode("production");
            afterAction();
          }}
        />
      )}
    </div>
  );
}
