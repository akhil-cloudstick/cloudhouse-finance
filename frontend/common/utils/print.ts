/* Ported from legacy/app.js's `printDoc(title, body)` (legacy/app.js:48-70) —
 * opens a print-friendly popup window with the given document body and
 * triggers the browser print dialog. Same behavior, same popup-blocked
 * handling (reported via a `toast` callback instead of a global `toast()`).
 *
 * The styles are NOT the same: they were re-themed to the CloudHouse identity along
 * with the rest of the UI. Note that this window is written with
 * document.write into a fresh document, so none of the app's CSS custom
 * properties exist inside it — every colour here has to be a literal, which
 * is why they come from PRINT_COLORS rather than var(). */
import { BRAND, printBrand, printColors } from "@/common/config/brand";

/** Escapes text interpolated into the print HTML strings. */
export const esc = (s: string) =>
  s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");

/** True on desktop browsers that can print a PDF/popup in place. Mobile and
 * tablet browsers (Android Chrome, iOS Safari) have no inline PDF viewer, so
 * the iframe/popup print flows silently do nothing there. */
export function canPrintInline(): boolean {
  if (typeof navigator === "undefined") return true;
  const ua = navigator.userAgent || "";
  const mobile = /Android|iPhone|iPad|iPod|Mobile/i.test(ua)
    || (/Macintosh/i.test(ua) && navigator.maxTouchPoints > 1); // iPadOS reports as Mac
  const pdfViewer = (navigator as Navigator & { pdfViewerEnabled?: boolean }).pdfViewerEnabled;
  return !mobile && pdfViewer !== false;
}

/** Saves a blob as a file. The object URL is revoked late: mobile Chrome
 * starts the download asynchronously and an immediate revoke cancels it. */
export function downloadBlob(blob: Blob, filename: string): void {
  const url = window.URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => window.URL.revokeObjectURL(url), 60_000);
}

/* Sends a PDF blob straight to the browser's print dialog instead of
 * downloading it — no visible "preview" tab, just Ctrl+P's picker. Loads
 * the blob into a hidden iframe and calls its contentWindow.print() once
 * the PDF has actually rendered; the iframe (and its object URL) are torn
 * down on the next afterprint/cancel so repeated prints don't leak either.
 * Shared by every server-rendered PDF print flow (indemnity bond, release
 * agreement, personal-loan bond) — moved here from loanService.ts so it's
 * not duplicated per module. */
export function printPdfBlob(blob: Blob, onReady?: () => void, filename = "document.pdf"): void {
  // Phones/tablets can't render a PDF inside an iframe or print it from
  // there, so the user gets the file instead.
  if (!canPrintInline()) {
    downloadBlob(blob, filename);
    onReady?.();
    return;
  }
  const url = window.URL.createObjectURL(blob);
  const iframe = document.createElement("iframe");
  iframe.style.position = "fixed";
  iframe.style.right = "0";
  iframe.style.bottom = "0";
  iframe.style.width = "0";
  iframe.style.height = "0";
  iframe.style.border = "0";
  iframe.src = url;
  document.body.appendChild(iframe);
  iframe.onload = () => {
    // Before print(): in some browsers print() blocks until the dialog
    // closes, which would leave a progress overlay sitting over it.
    onReady?.();
    const win = iframe.contentWindow;
    if (!win) return;
    const cleanup = () => {
      window.URL.revokeObjectURL(url);
      iframe.remove();
    };
    win.addEventListener("afterprint", cleanup, { once: true });
    // Fallback in case afterprint never fires (e.g. print dialog cancelled
    // in some browsers) — keep the iframe around long enough to print.
    setTimeout(cleanup, 60_000);
    win.focus();
    win.print();
  };
}

/* The backend renders each document through headless Chrome, which takes a
 * few seconds, and nothing on screen used to change in that time — so staff
 * clicked Print again. This puts a full-screen "Preparing document…" overlay
 * up for the whole wait, from request start until the print dialog opens.
 *
 * Plain DOM rather than React state: it is shared by every print flow in
 * every module (loans, requests, personal loans, investments) and needs no
 * per-screen wiring. Reference-counted so overlapping jobs keep it up until
 * the last one finishes. */
let printOverlay: HTMLDivElement | null = null;
let printJobs = 0;

function showPrintProgress(label: string): () => void {
  printJobs++;
  if (!printOverlay) {
    printOverlay = document.createElement("div");
    printOverlay.className = "print-progress";
    printOverlay.setAttribute("role", "status");
    printOverlay.setAttribute("aria-live", "polite");
    printOverlay.innerHTML = `<div class="print-progress-card"><span class="print-progress-spinner"></span><span class="print-progress-label"></span></div>`;
    document.body.appendChild(printOverlay);
  }
  const labelEl = printOverlay.querySelector(".print-progress-label");
  if (labelEl) labelEl.textContent = label;
  let done = false;
  return () => {
    if (done) return;
    done = true;
    printJobs--;
    if (printJobs <= 0 && printOverlay) {
      printJobs = 0;
      printOverlay.remove();
      printOverlay = null;
    }
  };
}

/* Fetches a server-rendered PDF and sends it to the print dialog, with the
 * progress overlay above shown throughout. Errors still reject, so callers
 * keep their own toasts. */
export async function printPdfJob(fetchBlob: () => Promise<Blob>, label = "Preparing document…", filename = "document.pdf"): Promise<void> {
  const hide = showPrintProgress(label);
  try {
    const blob = await fetchBlob();
    printPdfBlob(blob, hide, filename);
    // Safety net: an iframe that never fires onload must not leave the
    // screen covered.
    setTimeout(hide, 15_000);
  } catch (err) {
    hide();
    throw err;
  }
}

/**
 * The masthead every printed document opens with: the legal name, the
 * descriptor, the KML registration number and the contact numbers.
 *
 * This exists because the brand used to be written inline as
 * `<h1>CLOUDHOUSE Finance</h1>` in five separate templates across three
 * files, two of which were copy-pasted duplicates of each other — so the
 * pledge slip and the statement could and did drift apart. Pass the document
 * title (e.g. "Gold Loan Pledge Slip") and it renders beneath the brand.
 */
export function brandHeader(docTitle?: string): string {
  // The signed-in business's own particulars, falling back to the platform
  // brand field by field — see printBrand.
  const B = printBrand();
  return `<header class="brandhead">
    <div class="bh-name">${esc(B.legalName.toUpperCase())}</div>
    <div class="bh-desc">${esc(BRAND.descriptor)}</div>
    <div class="bh-meta">${esc(B.kmlRegLabel)} &nbsp;·&nbsp; ${esc(B.phones)}</div>${B.addressLine ? `
    <div class="bh-meta">${esc(B.addressLine)}</div>` : ""}
    <div class="bh-rule"></div>
    ${docTitle ? `<h2>${esc(docTitle)}</h2>` : ""}
  </header>`;
}

/* Script appended to every printable tab: print once loaded, close afterwards. */
const SELF_PRINT_SCRIPT = `<script>window.addEventListener("load",function(){setTimeout(function(){try{window.focus();window.print()}catch(e){}},400)});window.addEventListener("afterprint",function(){window.close()});</script>`;

/* Opens a printable HTML document in its own tab and prints it from there.
 *
 * The tab is opened with noopener from a blob: URL rather than window.open("")
 * + document.write. A document.write popup keeps its opener, so both live in
 * one browser process, and window.print() in the popup freezes the opener too:
 * the whole app (the Documents menu included) went dead until the print dialog
 * closed, and no second document could be opened meanwhile. A noopener tab is
 * its own browsing context, so the app stays usable while a print dialog is up.
 * (noopener means window.open returns null even on success, so a popup block
 * cannot be detected here.) The object URL is revoked late so the tab can load. */
export function openPrintableTab(html: string): void {
  const url = URL.createObjectURL(new Blob([html.replace("</body>", SELF_PRINT_SCRIPT + "</body>")], { type: "text/html" }));
  const a = document.createElement("a");
  a.href = url;
  a.target = "_blank";
  a.rel = "noopener noreferrer";
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 120_000);
}

export function openPrintWindow(title: string, body: string, onBlocked: (msg: string) => void) {
  // Documents built elsewhere (the server's slip / statement styles) carry their own @page margin, which brings the
  // browser's date / title header and footer back. Drop those rules: this window sets a zero page margin itself.
  body = body.replace(/@page[^{]*{[^}]*}/g, "");
  // Resolved per call, not at module load: the colour belongs to whichever
  // business is signed in, and this module is imported once for all of them.
  const C = printColors();
  const html = `<!DOCTYPE html><html><head><meta charset="UTF-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>${title}</title><style>
    /* Print documents cannot rely on next/font, which only injects its faces
       into the app document — so these name the families and fall back to
       system stacks rather than fetching webfonts into a popup. */
    body{font-family:'Inter','Segoe UI',ui-sans-serif,system-ui,-apple-system,Helvetica,Arial,sans-serif;color:${C.ink};margin:40px auto;max-width:760px;line-height:1.55;font-size:14px;padding:0 20px}
    h1{font-size:20px;text-align:center;margin:0 0 2px;letter-spacing:1px}
    h2{font-size:15px;text-align:center;margin:0 0 18px;font-weight:normal;color:${C.muted}}
    .brandhead{text-align:center;margin:0 0 20px}
    .brandhead .bh-name{font-family:'Montserrat','Segoe UI',sans-serif;font-size:17px;font-weight:800;letter-spacing:.06em;color:${C.brandDeep}}
    .brandhead .bh-desc{font-size:10.5px;font-weight:600;letter-spacing:.28em;text-transform:uppercase;color:${C.brand};margin-top:3px}
    .brandhead .bh-meta{font-size:10.5px;color:${C.muted};margin-top:5px}
    /* The one gold element on the page, matching the badge in the wordmark. */
    .brandhead .bh-rule{height:2px;background:${C.accent};width:96px;margin:12px auto 14px}
    .brandhead h2{margin:0}
    table{width:100%;border-collapse:collapse;margin:14px 0}
    th,td{border:1px solid ${C.line};padding:6px 8px;font-size:13px;text-align:left;vertical-align:middle}
    th{background:${C.tint};color:${C.brandDeep};font-weight:600}
    .num{text-align:right;font-variant-numeric:tabular-nums}
    ol li{margin-bottom:10px;text-align:justify}
    .sig{display:flex;justify-content:space-between;gap:20px;margin-top:60px}
    /* Direct children only: a nested div (an embedded slip's .lender-sig wrapper) must keep its own positioning. */
    .sig>div{flex:1;text-align:center;position:relative}
    .sig span{display:block;border-top:1px solid ${C.ink};padding-top:6px;margin-top:44px;font-size:12.5px}
    /* Absolutely positioned — sits inside the existing blank gap the 44px
     * margin-top above already reserves, rather than adding its own height
     * to the flow. Only the Lender's side has this image; if it were a
     * normal flow element instead, its line would render lower than the
     * Borrower's identical (image-less) line beside it, since each .sig
     * div sizes independently. */
    .lender-sig{position:absolute;top:18px;left:50%;transform:translateX(-50%);width:115px;height:auto}
    .muted{color:${C.muted};font-size:12.5px}
    /* Long text (descriptions, remarks, additional info) wraps inside its box and continues on the next line. */
    body{overflow-wrap:anywhere;word-break:break-word}
    table{table-layout:auto;max-width:100%}
    th,td,p,li,div{overflow-wrap:anywhere;word-break:break-word;min-width:0}
    /* A zero page margin is what makes browsers leave out their own date / title / URL header and footer;
       the margin the page needs comes from the body padding instead. */
    @page{size:A4;margin:0}
    @media print{
      .noprint{display:none}
      /* !important: an embedded server document (the TML Gold Deposit Receipt) sets body{margin:0;padding:0} for its own
         PDF, which would otherwise remove this padding and print it edge to edge on a zero-margin page. */
      body{margin:0 auto !important;padding:12mm 14mm !important;max-width:none;box-sizing:border-box;width:100%}
      tr{page-break-inside:avoid}
    }
  </style></head><body>${body}
  <div class="noprint" style="text-align:center;margin-top:30px">
    <button onclick="window.print()" style="padding:10px 26px;font-size:14px;cursor:pointer">🖨 Print</button></div>
  </body></html>`;
  // No popup printing on phones/tablets (and the popup would be blocked after
  // the awaited fetch) — hand over the document as a file to open and print.
  if (!canPrintInline()) {
    downloadBlob(new Blob([html], { type: "text/html" }), `${title.replace(/[\\/:*?"<>|]+/g, "-")}.html`);
    return;
  }
  void onBlocked;
  openPrintableTab(html);
}
