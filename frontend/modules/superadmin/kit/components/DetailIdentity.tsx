import type { ReactNode } from "react";
import { SuperAdminIcon } from "./SuperAdminIcon";

type DetailIdentityProps = {
  /** The business's logo or colour swatch. */
  mark: ReactNode;
  name: string;
  code: string;
  status: string;
  signInUrl: string;
  onCopy: () => void;
  copied?: boolean | undefined;
  /** Extra chips after the status (Demo, expiry). */
  chips?: ReactNode;
};

/** Back button's neighbour: logo · name · code · status · copy / open sign-in link, all on one row. */
export function DetailIdentity({ mark, name, code, status, signInUrl, onCopy, copied, chips }: DetailIdentityProps) {
  return (
    <div className="sa-ident">
      {mark}
      <h2>{name}</h2>
      <code>{code}</code>
      <span className={`sa-chip ${status}`}>{status}</span>
      {chips}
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
