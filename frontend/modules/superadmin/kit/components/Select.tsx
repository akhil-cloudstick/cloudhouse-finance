
import { useEffect, useId, useRef, useState } from "react";

/* A themed dropdown, replacing the native <select> everywhere in this console.
 *
 * WHY this exists at all, given a <select> is smaller, accessible for free and
 * already carried the console's border, radius and custom caret: none of that
 * reaches the part people actually look at. A native select's POPUP LIST is
 * drawn by the operating system, outside the page, and CSS cannot touch it —
 * no background, no radius, no brand colour, no font. So every dropdown in the
 * wizard looked correct until it was opened, and then showed a raw Windows
 * list in the middle of a themed modal. Styling `option` does not fix it
 * either; support is partial and platform-dependent.
 *
 * The trade is real and worth stating: this component owns keyboard support,
 * focus and outside-click behaviour that the browser used to provide. Those
 * are implemented below rather than assumed — if a dropdown here is ever less
 * usable by keyboard than a native one, that is a bug in this file, not an
 * acceptable cost of the styling. */

export type SelectOption = {
  value: string;
  label: string;
};

type Props = {
  value: string;
  onChange: (value: string) => void;
  options: SelectOption[];
  /* Rendered when the value matches no option — a business on a policy that
     has since been retired, say. Shown rather than falling back silently to
     the first option, which would misreport what is stored. */
  placeholder?: string;
  disabled?: boolean;
  /* Labels the button for screen readers where the visible <label> is not
     already associated with it. */
  ariaLabel?: string;
  /* A search box at the top of the list for long lists (every language). Every word typed must appear somewhere in the
     label, in any order, so "arab emir" finds "Arabic (Emirates)". */
  searchable?: boolean;
};

export function Select({ value, onChange, options, placeholder = "Select…", disabled, ariaLabel, searchable }: Props) {
  const [query, setQuery] = useState("");
  const [open, setOpen] = useState(false);
  /* The row the keyboard is on, which is NOT the selection: arrowing through
     the list must not commit a value until Enter. -1 means "nothing yet". */
  const [activeIdx, setActiveIdx] = useState(-1);
  /* Whether the list opens upward. These dropdowns live inside a modal body
     that scrolls, so one opened near the bottom of the wizard would otherwise
     be cut off at the modal's edge with no indication there was more. */
  const [dropUp, setDropUp] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);
  const listRef = useRef<HTMLUListElement>(null);
  const listId = useId();
  /* Type-ahead: letters typed while the dropdown has focus accumulate for a moment and jump to the first option whose
     label starts with them, so in a long list (every language) typing "T" goes to the T's. */
  const typed = useRef("");
  const typedTimer = useRef<ReturnType<typeof setTimeout> | null>(null);

  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  const shown = searchable && words.length ? options.filter((o) => words.every((w) => o.label.toLowerCase().includes(w) || o.value.toLowerCase() === w)) : options;
  const selectedIdx = options.findIndex((o) => o.value === value);
  const selected = selectedIdx >= 0 ? options[selectedIdx] : null;

  /* Close on any click that is not inside this dropdown. Listening on the
     document (not a backdrop element) so it also closes when the click lands
     on another control in the same modal. */
  useEffect(() => {
    if (!open) return;
    function onPointerDown(e: MouseEvent) {
      if (!rootRef.current?.contains(e.target as Node)) setOpen(false);
    }
    document.addEventListener("mousedown", onPointerDown);
    return () => document.removeEventListener("mousedown", onPointerDown);
  }, [open]);

  /* Keep the active row in view when arrowing past the edge of a list that
     scrolls — without this the highlight moves invisibly. */
  useEffect(() => {
    if (!open || activeIdx < 0) return;
    const node = listRef.current?.querySelectorAll(".sa-select-option")[activeIdx] as HTMLElement | undefined;
    node?.scrollIntoView({ block: "nearest" });
  }, [open, activeIdx]);

  function openList() {
    if (disabled) return;
    /* Decide the direction BEFORE painting, from the space actually left
       below the control. LIST_MAX must stay in step with .sa-select-list's
       max-height in superadmin.css. */
    const LIST_MAX = 240;
    const rect = rootRef.current?.getBoundingClientRect();
    if (rect) {
      const below = window.innerHeight - rect.bottom;
      /* Only flip when there is genuinely more room above — otherwise a
         cramped viewport would move the list somewhere equally clipped. */
      setDropUp(below < LIST_MAX && rect.top > below);
    }
    setQuery("");
    setActiveIdx(searchable ? 0 : selectedIdx >= 0 ? selectedIdx : 0);
    setOpen(true);
  }

  function commit(idx: number) {
    const option = shown[idx];
    if (!option) return;
    onChange(option.value);
    setOpen(false);
  }

  function typeAhead(key: string) {
    const wasEmpty = typed.current === "";
    typed.current = (typed.current + key).toLowerCase();
    if (typedTimer.current) clearTimeout(typedTimer.current);
    typedTimer.current = setTimeout(() => (typed.current = ""), 700);
    /* One letter repeated cycles through the options that start with it, starting after the current row. */
    const from = wasEmpty && open ? activeIdx + 1 : Math.max(activeIdx, 0);
    const at = (i: number) => options[i]?.label.toLowerCase().startsWith(typed.current);
    let found = -1;
    for (let n = 0; n < options.length && found < 0; n++) {
      const i = (from + n) % options.length;
      if (at(i)) found = i;
    }
    if (found < 0) return;
    if (!open) openList();
    setActiveIdx(found);
  }

  function onKeyDown(e: React.KeyboardEvent) {
    if (disabled) return;

    /* A letter or digit (or a space inside a word being typed) searches; with the list closed it opens the list there. */
    if (searchable && e.key.length === 1 && !e.ctrlKey && !e.metaKey && !e.altKey && e.key !== " ") {
      if ((e.target as HTMLElement).tagName === "INPUT") return;
      e.preventDefault();
      openList();
      setQuery(e.key);
      return;
    }
    if (searchable && (e.target as HTMLElement).tagName === "INPUT" && e.key === " ") return;
    if (e.key.length === 1 && !e.ctrlKey && !e.metaKey && !e.altKey && (e.key !== " " || typed.current !== "")) {
      e.preventDefault();
      typeAhead(e.key);
      return;
    }

    if (!open) {
      /* Enter is deliberately NOT in this list. The dropdown lives inside a
         <form>, and opening on Enter would swallow the keystroke that submits
         it — or, worse, submit the form on the way past. */
      if (e.key === "ArrowDown" || e.key === "ArrowUp" || e.key === " ") {
        e.preventDefault();
        openList();
      }
      return;
    }

    switch (e.key) {
      case "Escape":
        e.preventDefault();
        setOpen(false);
        break;
      case "Enter":
      case " ":
        e.preventDefault();
        commit(activeIdx);
        break;
      case "ArrowDown":
        e.preventDefault();
        setActiveIdx((i) => (shown.length ? (i + 1) % shown.length : 0)); /* wraps past the last option */
        break;
      case "ArrowUp":
        e.preventDefault();
        setActiveIdx((i) => (shown.length ? (i - 1 + shown.length) % shown.length : 0)); /* wraps before the first option */
        break;
      case "Home":
        e.preventDefault();
        setActiveIdx(0);
        break;
      case "End":
        e.preventDefault();
        setActiveIdx(shown.length - 1);
        break;
      case "Tab":
        /* Let focus leave, but do not leave a popup hanging over the field
           the user just moved to. */
        setOpen(false);
        break;
    }
  }

  return (
    <div className={`sa-select${open ? " open" : ""}`} ref={rootRef}>
      <button
        type="button"
        className="sa-select-btn"
        disabled={disabled}
        onClick={() => (open ? setOpen(false) : openList())}
        onKeyDown={onKeyDown}
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-controls={open ? listId : undefined}
        aria-label={ariaLabel}
      >
        <span className={selected ? "" : "sa-select-placeholder"}>{selected ? selected.label : placeholder}</span>
        <svg
          className="sa-select-caret"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          strokeWidth="2"
          strokeLinecap="round"
          strokeLinejoin="round"
          aria-hidden="true"
        >
          <path d="m6 9 6 6 6-6" />
        </svg>
      </button>

      {open && (
        <ul className={`sa-select-list${dropUp ? " up" : ""}`} role="listbox" id={listId} ref={listRef} tabIndex={-1}>
          {searchable && (
            <li className="sa-select-search" role="presentation">
              <input
                autoFocus
                autoComplete="off"
                value={query}
                placeholder="Search…"
                aria-label="Search"
                onChange={(e) => {
                  setQuery(e.target.value);
                  setActiveIdx(0);
                }}
                onKeyDown={onKeyDown}
                onMouseDown={(e) => e.stopPropagation()}
              />
            </li>
          )}
          {searchable && shown.length === 0 && <li className="sa-select-empty">No match</li>}
          {shown.map((o, i) => (
            <li
              key={o.value}
              role="option"
              aria-selected={o.value === value}
              className={`sa-select-option${i === activeIdx ? " active" : ""}${
                o.value === value ? " selected" : ""
              }`}
              /* mouseDown, not click: the document listener above closes the
                 list on mousedown, so a click handler would never fire. */
              onMouseDown={(e) => {
                e.preventDefault();
                commit(i);
              }}
              onMouseEnter={() => setActiveIdx(i)}
            >
              {o.label}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
