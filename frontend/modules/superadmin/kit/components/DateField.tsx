import { useEffect, useRef, useState } from "react";
import "../styles/parts.css";

/* A themed date picker for the console, replacing the browser's own
 * <input type="date"> so every console's dates look the same: a field like the
 * other inputs that opens a month calendar with Today and (optionally) Clear.
 * The value is "yyyy-MM-dd", "" when empty — the same strings the native input
 * gave, so callers only change the tag. */

type DateFieldProps = {
  value: string;
  onChange: (value: string) => void;
  min?: string | undefined;
  max?: string | undefined;
  /** Shows "Clear", which sets "". */
  clearable?: boolean | undefined;
  placeholder?: string | undefined;
  disabled?: boolean | undefined;
  id?: string | undefined;
  ariaLabel?: string | undefined;
};

const MONTHS = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];
const DAYS = ["Mo", "Tu", "We", "Th", "Fr", "Sa", "Su"];
const pad = (n: number) => String(n).padStart(2, "0");
const ymd = (y: number, m: number, d: number) => `${y}-${pad(m + 1)}-${pad(d)}`;

function parse(s: string | undefined) {
  const m = s ? /^(\d{4})-(\d{2})-(\d{2})/.exec(s) : null;
  return m ? { y: Number(m[1]), m: Number(m[2]) - 1, d: Number(m[3]) } : null;
}

function todayYmd() {
  const t = new Date();
  return ymd(t.getFullYear(), t.getMonth(), t.getDate());
}

function shown(s: string) {
  const p = parse(s);
  return p ? `${pad(p.d)} ${MONTHS[p.m].slice(0, 3)} ${p.y}` : "";
}

export function DateField({ value, onChange, min, max, clearable, placeholder = "Pick a date", disabled, id, ariaLabel }: DateFieldProps) {
  const [open, setOpen] = useState(false);
  const [dropUp, setDropUp] = useState(false);
  const start = parse(value) ?? parse(todayYmd())!;
  const [month, setMonth] = useState({ y: start.y, m: start.m });
  const rootRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    function onPointerDown(e: MouseEvent) {
      if (!rootRef.current?.contains(e.target as Node)) setOpen(false);
    }
    document.addEventListener("mousedown", onPointerDown);
    return () => document.removeEventListener("mousedown", onPointerDown);
  }, [open]);

  function openCalendar() {
    if (disabled) return;
    const at = parse(value) ?? parse(todayYmd())!;
    setMonth({ y: at.y, m: at.m });
    const rect = rootRef.current?.getBoundingClientRect();
    if (rect) {
      const below = window.innerHeight - rect.bottom;
      setDropUp(below < 330 && rect.top > below);
    }
    setOpen(true);
  }

  const outside = (day: string) => (!!min && day < min) || (!!max && day > max);
  const pick = (day: string) => {
    if (outside(day)) return;
    onChange(day);
    setOpen(false);
  };
  const step = (by: number) => setMonth(({ y, m }) => ({ y: y + Math.floor((m + by) / 12), m: (((m + by) % 12) + 12) % 12 }));

  // Monday-first grid of the month, padded with blanks.
  const first = (new Date(month.y, month.m, 1).getDay() + 6) % 7;
  const count = new Date(month.y, month.m + 1, 0).getDate();
  const cells: (number | null)[] = [...Array(first).fill(null), ...Array.from({ length: count }, (_, i) => i + 1)];
  const today = todayYmd();

  return (
    <div
      className={`sa-date${open ? " open" : ""}`}
      ref={rootRef}
      onKeyDown={(e) => {
        if (e.key !== "Escape" || !open) return;
        e.preventDefault();
        setOpen(false);
      }}
    >
      <button type="button" id={id} className="sa-select-btn" disabled={disabled} aria-label={ariaLabel} aria-expanded={open} onClick={() => (open ? setOpen(false) : openCalendar())}>
        <span className={value ? undefined : "sa-select-placeholder"}>{value ? shown(value) : placeholder}</span>
        <svg className="sa-select-caret" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
          <rect x="3" y="4" width="18" height="18" rx="2" />
          <path d="M16 2v4M8 2v4M3 10h18" />
        </svg>
      </button>
      {open && (
        <div className={`sa-date-pop${dropUp ? " up" : ""}`} role="dialog" aria-label="Choose a date">
          <div className="sa-date-head">
            <button type="button" className="sa-pager-btn" onClick={() => step(-1)} aria-label="Previous month">
              ‹
            </button>
            <b>
              {MONTHS[month.m]} {month.y}
            </b>
            <button type="button" className="sa-pager-btn" onClick={() => step(1)} aria-label="Next month">
              ›
            </button>
          </div>
          <div className="sa-date-grid">
            {DAYS.map((d) => (
              <span key={d} className="sa-date-dow">
                {d}
              </span>
            ))}
            {cells.map((d, i) => {
              if (d === null) return <span key={`b${i}`} />;
              const day = ymd(month.y, month.m, d);
              const cls = ["sa-date-day", day === value ? "selected" : "", day === today ? "today" : ""].filter(Boolean).join(" ");
              return (
                <button key={day} type="button" className={cls} disabled={outside(day)} onClick={() => pick(day)}>
                  {d}
                </button>
              );
            })}
          </div>
          <div className="sa-date-foot">
            {clearable ? (
              <button
                type="button"
                className="sa-link-btn"
                disabled={!value}
                onClick={() => {
                  onChange("");
                  setOpen(false);
                }}
              >
                Clear
              </button>
            ) : (
              <span />
            )}
            <button type="button" className="sa-link-btn" disabled={outside(today)} onClick={() => pick(today)}>
              Today
            </button>
          </div>
        </div>
      )}
    </div>
  );
}
