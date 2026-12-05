type DetailTab = { id: string; label: string };

type DetailTabsProps = {
  tabs: DetailTab[];
  active: string;
  onChange: (id: string) => void;
};

/** The business detail tab strip, the same in the ERP, POS and Finance consoles. */
export function DetailTabs({ tabs, active, onChange }: DetailTabsProps) {
  return (
    <div className="sa-tabs" role="tablist">
      {tabs.map((t) => (
        <button
          key={t.id}
          type="button"
          role="tab"
          aria-selected={active === t.id}
          className={`sa-tab${active === t.id ? " on" : ""}`}
          onClick={() => onChange(t.id)}
        >
          {t.label}
        </button>
      ))}
    </div>
  );
}
