import type { ReactNode } from "react";
import { DEFAULT_BRAND_COLOR } from "../config/theme";
import { SuperAdminIcon } from "./SuperAdminIcon";

type DetailIdentityProps = {
  logoUrl?: string | null | undefined;
  /** Swatch colour when there is no logo. */
  color?: string | null | undefined;
  name: string;
  code: string;
  status: string;
  signInUrl: string;
  onCopy: () => void;
  copied?: boolean | undefined;
};

/** Next to the back button: logo (or colour square) · name · code · status · copy / open sign-in link, on one row.
 * Exactly this and nothing more in every console. */
export function DetailIdentity({ logoUrl, color, name, code, status, signInUrl, onCopy, copied }: DetailIdentityProps) {
  const mark: ReactNode = logoUrl ? (
    <img className="sa-ident-mark" src={logoUrl} alt="" />
  ) : (
    <span className="sa-ident-mark" style={{ background: color || DEFAULT_BRAND_COLOR }} />
  );
  return (
    <div className="sa-ident">
      {mark}
      <h2>{name}</h2>
      <code>{code}</code>
      <span className={`sa-chip ${status}`}>{status}</span>
      <button type="button" className="sa-ident-ico" title="Copy sign-in link" onClick={onCopy}>
        <SuperAdminIcon name="copy" />
      </button>
      <a className="sa-ident-ico" href={signInUrl} target="_blank" rel="noreferrer" title="Open sign-in page">
        <SuperAdminIcon name="external" />
      </a>
      {copied && <span className="sa-ident-note">Copied</span>}
    </div>
  );
}
