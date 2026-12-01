const path = require("node:path");
const fs = require("node:fs");

function bucketBase() {
  const { S3_ENDPOINT, S3_BUCKET, S3_FOLDER } = process.env;
  if (!S3_ENDPOINT || !S3_BUCKET) return "";
  return [S3_ENDPOINT.replace(/\/+$/, ""), S3_BUCKET, (S3_FOLDER || "").replace(/^\/+|\/+$/g, "")]
    .filter(Boolean)
    .join("/");
}

// This tenant's own subfolder in B2, so its update check never sees another tenant's version.
function updateUrl(tenantSlug) {
  const base = bucketBase();
  if (!base) return "";
  return `${base}/${process.env.RELEASE_TENANT || tenantSlug || "common"}`;
}

// The shared "common" folder every tenant's app also checks, for a content-only release.
function contentUrl() {
  const base = bucketBase();
  return base ? `${base}/common` : "";
}

// Tenant subdomain from NEXT_PUBLIC_API_BASE's host; falls back to "default"
// (e.g. localhost) so local testing still refreshes the icon.
function slugFromApiBase(apiBase) {
  // DESKTOP_TENANT names the business directly (its code, e.g. "default"), for when the API address does not carry it:
  // a localhost or shared address would otherwise give "default", and an address with another subdomain that business.
  const forced = (process.env.DESKTOP_TENANT || "").trim().toLowerCase();
  if (forced) return forced;
  try {
    const host = new URL(apiBase).hostname.toLowerCase();
    const labels = host.split(".");
    return labels.length >= 3 ? labels[0] : "default";
  } catch {
    return null;
  }
}

/* Fetches the tenant's public branding straight from the backend (the build only needs its code, for the update feed), the
 * same unauthenticated endpoint the sign-in page itself calls. Never throws:
 * a build with no NEXT_PUBLIC_API_BASE, or a backend that's unreachable at
 * build time, should still produce the default-branded exe rather than fail. */
async function fetchTenantBranding(apiBase) {
  const slug = slugFromApiBase(apiBase);
  if (!slug) return null;
  try {
    const base = apiBase.replace(/\/+$/, "");
    // The host-resolved lookup is what the sign-in page uses (the subdomain is matched to the business); the by-code
    // one only matches when the subdomain equals the business code. An unknown code answers with the platform default
    // (no logo), which is why the exe got the plain "C" icon, so ask by host first and take the first answer with a logo.
    let data = null;
    const byCode = `${base}/public/branding/${encodeURIComponent(slug)}`;
    // a business named explicitly is looked up by its code only: the host-resolved answer is for whatever the address maps to
    const urls = (process.env.DESKTOP_TENANT || "").trim() ? [byCode] : [`${base}/public/branding`, byCode];
    for (const url of urls) {
      const res = await fetch(url);
      if (!res.ok) continue;
      const body = await res.json();
      const found = body && body.data;
      if (!found) continue;
      data = data && !found.logo_url ? data : found;
      if (found.logo_url) break;
    }
    if (!data) return null;
    const origin = new URL(apiBase).origin;
    const logoUrl = data.logo_url ? new URL(data.logo_url, origin).toString() : "";
    const name = data.name || data.legal_name || data.short_name || slug;
    const brandColor = /^#[0-9a-f]{6}$/i.test(data.brand_color || "") ? data.brand_color : "#6054bf";
    return { slug, name, logoUrl, brandColor };
  } catch {
    return null;
  }
}

// The app icon on every OS is the CloudHouse Finance logo (public/cloudhouse-icon.png), never the business's.
async function generateDefaultIcon(root) {
  await generateIconFromBuffer(fs.readFileSync(path.join(root, "public", "cloudhouse-icon.png")), root);
}

async function generateIconFromBuffer(logoBuffer, root) {
  const sharp = require("sharp");

  const trimmed = await sharp(logoBuffer).ensureAlpha().trim().png().toBuffer();
  const meta = await sharp(trimmed).metadata();
  const size = Math.max(meta.width, meta.height);
  const square = await sharp(trimmed)
    .resize({ width: size, height: size, fit: "contain", background: { r: 0, g: 0, b: 0, alpha: 0 } })
    .png()
    .toBuffer();

  const winDir = path.join(root, "build", "windows");
  for (const px of [256, 48, 32, 16]) {
    await sharp(square).resize(px, px).toFile(path.join(winDir, `icon-${px}.png`));
  }
  await sharp(square).resize(256, 256).toFile(path.join(winDir, "icon.png"));
  await writeMacIcon(square, root);
}

/* The macOS icon (build/mac/icon.icns) from the same square logo. An .icns is a
 * list of PNGs tagged by size, so sharp makes it on any OS with no Apple tools.
 * The logo sits inside Apple's grid margin (824 of 1024) like every Mac icon;
 * without this file the app showed a blank white square in the Dock. */
async function writeMacIcon(square, root) {
  const sharp = require("sharp");
  const canvas = 1024;
  const body = 824;
  const big = await sharp(square)
    .resize(body, body, { fit: "contain", background: { r: 0, g: 0, b: 0, alpha: 0 } })
    .extend({ top: 100, bottom: 100, left: 100, right: 100, background: { r: 0, g: 0, b: 0, alpha: 0 } })
    .png()
    .toBuffer();
  // ic10 1024, ic09 512, ic08 256, ic07 128, ic14 512 (256@2x), ic13 256 (128@2x), ic12 64 (32@2x), ic11 32 (16@2x)
  const entries = [["ic10", canvas], ["ic09", 512], ["ic14", 512], ["ic08", 256], ["ic13", 256], ["ic07", 128], ["ic12", 64], ["ic11", 32]];
  const chunks = [];
  for (const [type, px] of entries) {
    const png = px === canvas ? big : await sharp(big).resize(px, px).png().toBuffer();
    const head = Buffer.alloc(8);
    head.write(type, 0, "ascii");
    head.writeUInt32BE(png.length + 8, 4);
    chunks.push(head, png);
  }
  const fileHead = Buffer.alloc(8);
  fileHead.write("icns", 0, "ascii");
  fileHead.writeUInt32BE(8 + chunks.reduce((n, c) => n + c.length, 0), 4);
  const macDir = path.join(root, "build", "mac");
  fs.mkdirSync(macDir, { recursive: true });
  fs.writeFileSync(path.join(macDir, "icon.icns"), Buffer.concat([fileHead, ...chunks]));
}

/* Regenerates desktop/rsrc_windows_amd64.syso from the CloudHouse Finance PNGs
 * in build/windows/ — Go's build tool links whatever .syso sits next to
 * main.go automatically. The exe is always CloudHouse Finance (name, icon,
 * properties); only the page inside the window shows the business. */
// The exe's details (Properties, Task Manager) always read "CloudHouse Finance"; `version` stamps this release's number.
function regenerateWindowsResource(root, run, version) {
  const dir = path.join(root, "desktop", "winres");
  const stamp = version ? ["--file-version", version, "--product-version", version] : [];
  run("go", ["run", "github.com/tc-hib/go-winres@latest", "make", "--in", "winres.json", "--out", "../rsrc", "--arch", "amd64", ...stamp], { cwd: dir });
}

module.exports = {
  fetchTenantBranding,
  generateDefaultIcon,
  regenerateWindowsResource,
  updateUrl,
  contentUrl,
};
