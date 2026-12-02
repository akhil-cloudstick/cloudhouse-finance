"use client";

import { ConvertDemoModal, DemoPeriodModal, ExtendDemoModal, NewDemoModal } from "@/modules/superadmin/kit/components/DemoControls";
import { convertDemo, extendDemo, getDemoSettings, setDemoSettings } from "@/modules/superadmin/services/superadminService";
import type { Business } from "@/modules/superadmin/types/superadmin-types";

/* Production / Demo dialogs for this console: the shared kit dialogs, wired to Gold Finance's own API. */

export const isDemo = (b: Pick<Business, "access_mode">) => b.access_mode === "demo";

const loadDefaultDays = async () => ({ defaultDays: (await getDemoSettings()).default_days });

export function DemoPeriodDialog({ onClose }: { onClose: () => void }) {
  return <DemoPeriodModal load={loadDefaultDays} save={(days, reason) => setDemoSettings(days, reason)} onClose={onClose} />;
}

export function NewDemoDialog({ onContinue, onClose }: { onContinue: (v: { days: number; code: string }) => void; onClose: () => void }) {
  return <NewDemoModal loadDefaultDays={loadDefaultDays} onContinue={onContinue} onClose={onClose} />;
}

export function ExtendDemoDialog({ business, onClose, onDone }: { business: Business; onClose: () => void; onDone: () => void }) {
  return (
    <ExtendDemoModal
      name={business.name}
      expiresAt={business.demo_expires_at ?? null}
      save={(days, reason) => extendDemo(business.id, days, reason)}
      onClose={onClose}
      onDone={onDone}
    />
  );
}

export function ConvertDemoDialog({ business, onClose, onDone }: { business: Business; onClose: () => void; onDone: () => void }) {
  return (
    <ConvertDemoModal
      code={business.code}
      name={business.name}
      save={(v) => convertDemo(business.id, v)}
      onClose={onClose}
      onDone={onDone}
    />
  );
}
