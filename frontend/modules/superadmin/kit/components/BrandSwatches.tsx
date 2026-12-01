/* A business's brand colours as small chips, the same in every console's Business details card. */
export function BrandSwatches({ colors }: { colors: (string | null | undefined)[] }) {
  const list = colors.filter((c): c is string => !!c && c.trim() !== "");
  if (list.length === 0) return <>Default</>;
  return (
    <span className="sa-chips">
      {list.map((c) => (
        <span key={c} className="sa-chip tag" style={{ background: c, color: "#fff" }}>
          {c}
        </span>
      ))}
    </span>
  );
}
