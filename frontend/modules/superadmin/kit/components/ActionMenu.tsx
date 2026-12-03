import { useEffect, useRef, useState } from "react";

export type ActionItem = {
  label: string;
  onClick: () => void;
  tone?: "danger" | "primary" | undefined;
  disabled?: boolean | undefined;
  /** Draw a divider line above this item. */
  divider?: boolean | undefined;
};

type ActionMenuProps = {
  items: ActionItem[];
  label?: string;
};

/** The "Actions" drop-down on a business's detail toolbar — the same list pattern in the ERP, POS and Finance consoles. */
export function ActionMenu({ items, label = "Actions" }: ActionMenuProps) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const onDown = (e: PointerEvent) => {
      if (!ref.current?.contains(e.target as Node)) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setOpen(false);
    };
    document.addEventListener("pointerdown", onDown, true);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("pointerdown", onDown, true);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);

  return (
    <div className="sa-menu" ref={ref}>
      <button type="button" className="sa-btn" aria-haspopup="menu" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
        {label} <span aria-hidden>▾</span>
      </button>
      {open && (
        <div className="sa-menu-pop" role="menu">
          {items.map((it) => (
            <div key={it.label}>
              {it.divider && <div className="sa-menu-sep" />}
              <button
                type="button"
                role="menuitem"
                className={`sa-menu-item${it.tone ? ` ${it.tone}` : ""}`}
                disabled={it.disabled}
                onClick={() => {
                  setOpen(false);
                  it.onClick();
                }}
              >
                {it.label}
              </button>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
