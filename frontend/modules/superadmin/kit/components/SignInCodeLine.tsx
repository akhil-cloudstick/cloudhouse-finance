import { useState } from "react";
import "../styles/desktop.css";

/* The line at the foot of the Desktop app card, the same in every product: the
 * business's sign-in code — what its desktop app, its sign-in link and its
 * update feed are all tied to — with Copy. */
export function SignInCodeLine({ code }: { code: string }) {
  const [copied, setCopied] = useState(false);

  async function copy() {
    try {
      await navigator.clipboard.writeText(code);
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    } catch {
      /* clipboard blocked: the code is on screen to copy by hand */
    }
  }

  return (
    <div className="sa-dv-extra">
      <b>Sign-in code</b>
      <code>{code}</code>
      <span className="sa-dv-extra-actions">
        <button type="button" className="sa-link-btn" onClick={() => void copy()}>
          {copied ? "Copied" : "Copy"}
        </button>
      </span>
    </div>
  );
}
