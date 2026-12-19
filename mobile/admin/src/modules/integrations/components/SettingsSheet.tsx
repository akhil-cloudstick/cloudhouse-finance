import { useEffect, useState } from "react";
import { Pressable } from "react-native";
import { Sheet, SheetListItem, Txt, C } from "@/common/components/ui";
import { TENANT_MODULES } from "@/common/config/tenantModules";
import { useTheme } from "@/common/theme/ThemeProvider";
import { WhatsAppPanel } from "@/modules/integrations/components/WhatsAppPanel";
import { MetaWhatsAppPanel } from "@/modules/integrations/components/MetaWhatsAppPanel";
import { NotificationsPanel } from "@/modules/integrations/components/NotificationsPanel";
import { useAuth } from "@/common/providers/AuthProvider";

// Meta first, then the QR link (kept until every business has moved to Meta).
const WhatsAppSection = () => (
  <>
    <MetaWhatsAppPanel />
    <WhatsAppPanel />
  </>
);

// module: the business module super admin has to switch on; perm: the role permission ([module, key]) it needs.
const INTEGRATIONS: { key: string; label: string; sub: string; icon: string; module?: string; perm?: [string, string]; Panel: () => React.ReactNode }[] = [
  { key: "whatsapp", label: "WhatsApp", sub: "Send messages from your own number", icon: "share", module: TENANT_MODULES.whatsapp, Panel: WhatsAppSection },
  { key: "notifications", label: "Notifications", sub: "WhatsApp, SMS and email per message", icon: "bell", perm: ["Notification_Settings", "can_view_notification_settings"], Panel: NotificationsPanel },
];

type SettingsSheetProps = { visible: boolean; onClose: () => void };

export function SettingsSheet({ visible, onClose }: SettingsSheetProps) {
  const { hasModule } = useTheme();
  const { can } = useAuth();
  const items = INTEGRATIONS.filter((i) => (!i.module || hasModule(i.module)) && (!i.perm || can(i.perm[0], i.perm[1])));
  const [active, setActive] = useState<string | null>(null);
  const current = items.find((i) => i.key === active);

  useEffect(() => {
    if (!visible) setActive(null);
  }, [visible]);

  return (
    <Sheet visible={visible} onClose={onClose} title={current ? current.label : "Settings"} maxHeightPct={85}>
      {current ? (
        visible ? <current.Panel /> : null
      ) : items.length ? (
        items.map((i, n) => <SheetListItem key={i.key} first={n === 0} icon={i.icon} title={i.label} sub={i.sub} onPress={() => setActive(i.key)} />)
      ) : (
        <Txt style={{ color: C.muted, fontSize: 13, paddingVertical: 12 }}>No integrations are enabled for your business.</Txt>
      )}
      {current ? (
        <Pressable onPress={() => setActive(null)} style={{ paddingVertical: 12 }}>
          <Txt style={{ color: C.brandDeep, fontSize: 13, fontWeight: "600" }}>‹ All integrations</Txt>
        </Pressable>
      ) : null}
    </Sheet>
  );
}
