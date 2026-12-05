type ReviewRowProps = {
  label: string;
  value: string;
  changed?: boolean | undefined;
  emptyText?: string | undefined;
  /** A colour to show as a dot beside the value (Review of a branding colour). */
  swatch?: string | undefined;
};

export function ReviewRow({ label, value, changed, emptyText = "not set", swatch }: ReviewRowProps) {
  return (
    <div className={`sa-review-row${changed ? " changed" : ""}`}>
      <dt>{label}</dt>
      <dd className={value ? "" : "empty"}>
        {swatch && value ? (
          <i
            aria-hidden
            style={{
              display: "inline-block",
              width: 14,
              height: 14,
              borderRadius: "50%",
              background: swatch,
              boxShadow: "inset 0 0 0 1px oklch(0 0 0 / 15%)",
              verticalAlign: "-2px",
              marginRight: 8,
            }}
          />
        ) : null}
        {value || emptyText}
      </dd>
    </div>
  );
}
