type BackButtonProps = {
  label: string;
  onClick: () => void;
};

/** The "← All businesses" button at the start of every detail header: same arrow, size and look in each console. */
export function BackButton({ label, onClick }: BackButtonProps) {
  return (
    <button type="button" className="sa-btn sa-back" onClick={onClick}>
      <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
        <path d="m12 19-7-7 7-7" />
        <path d="M19 12H5" />
      </svg>
      {label}
    </button>
  );
}
