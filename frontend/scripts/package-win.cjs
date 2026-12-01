const { spawnSync } = require("node:child_process");
const crypto = require("node:crypto");
const fs = require("node:fs");
const path = require("node:path");
const { loadReleaseEnv } = require("./release-env.cjs");
const {
  fetchTenantBranding,
  generateDefaultIcon,
  regenerateWindowsResource,
  updateUrl,
  contentUrl,
} = require("./tenant-icon.cjs");

const root = path.join(__dirname, "..");
const { version: pkgVersion } = require(path.join(root, "package.json"));
const version = process.env.RELEASE_VERSION || pkgVersion;

loadReleaseEnv(root);

function run(cmd, args, opts = {}) {
  const result = spawnSync(cmd, args, { stdio: "inherit", cwd: root, shell: cmd === "node" ? false : true, ...opts });
  if (result.status !== 0) process.exit(result.status ?? 1);
}

const APP_NAME = "CloudHouse Finance";

/* The exe is CloudHouse Finance on every build: its icon, window title,
 * properties, installer and shortcuts. Only the page inside the window shows
 * the business's own name and logo. The business is still looked up (from
 * DESKTOP_API_BASE, or NEXT_PUBLIC_API_BASE for an older .env.local) because
 * its code picks the update feed folder and the installer's AppId. */
async function resolveTenant() {
  const apiBase = process.env.DESKTOP_API_BASE || process.env.NEXT_PUBLIC_API_BASE;
  const branding = apiBase ? await fetchTenantBranding(apiBase) : null;
  if (!branding && (process.env.DESKTOP_TENANT || "").trim()) {
    // A business was named explicitly, so a build on the shared feed would be the wrong product: stop instead of shipping it.
    console.error(`DESKTOP_TENANT="${process.env.DESKTOP_TENANT}" is set but its branding could not be fetched from ${apiBase}. Start the backend (or point DESKTOP_API_BASE at a reachable one) and build again.`);
    process.exit(1);
  }
  if (apiBase && !branding) console.warn(`Could not fetch tenant branding from ${apiBase} — building on the shared "common" feed.`);
  try {
    await generateDefaultIcon(root);
    regenerateWindowsResource(root, run, version);
  } catch (err) {
    console.warn(`Could not rebuild the app icon (${err.message}) — the exe keeps the icon already on disk.`);
  }
  return branding;
}

function findIscc() {
  const candidates = [
    process.env.ISCC_PATH,
    ...["7", "6"].flatMap((v) => [
      process.env.LOCALAPPDATA && path.join(process.env.LOCALAPPDATA, "Programs", `Inno Setup ${v}`, "ISCC.exe"),
      `C:\\Program Files (x86)\\Inno Setup ${v}\\ISCC.exe`,
      `C:\\Program Files\\Inno Setup ${v}\\ISCC.exe`,
    ]),
  ];
  return candidates.find((p) => p && fs.existsSync(p)) || null;
}

// PNG-embedded ICO (Vista+), so the installer icon needs no extra dependency.
function writeIco(pngPaths, icoPath) {
  const images = pngPaths.map((p) => fs.readFileSync(p));
  const header = Buffer.alloc(6 + 16 * images.length);
  header.writeUInt16LE(1, 2);
  header.writeUInt16LE(images.length, 4);
  let offset = header.length;
  images.forEach((img, i) => {
    const w = img.readUInt32BE(16);
    const h = img.readUInt32BE(20);
    const e = 6 + 16 * i;
    header.writeUInt8(w >= 256 ? 0 : w, e);
    header.writeUInt8(h >= 256 ? 0 : h, e + 1);
    header.writeUInt16LE(1, e + 4);
    header.writeUInt16LE(32, e + 6);
    header.writeUInt32LE(img.length, e + 8);
    header.writeUInt32LE(offset, e + 12);
    offset += img.length;
  });
  fs.writeFileSync(icoPath, Buffer.concat([header, ...images]));
}

// Stable per tenant, so a newer setup upgrades the existing install instead of adding a second one.
function appIdFor(slug) {
  const h = crypto.createHash("sha1").update(`cloudhouse-finance:${slug}`).digest("hex");
  return `{{${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20, 32)}}`.toUpperCase();
}

function buildInstaller(exePath, dist, branding) {
  const iscc = findIscc();
  if (!iscc) {
    console.warn("Inno Setup 6/7 not found (set ISCC_PATH or install it) — built the portable exe only, no setup file.");
    return null;
  }
  const slug = branding ? branding.slug : "cloudhouse";
  const winDir = path.join(root, "build", "windows");
  const icon = path.join(require("node:os").tmpdir(), `${slug}-installer.ico`);
  writeIco([256, 48, 32, 16].map((px) => path.join(winDir, `icon-${px}.png`)), icon);

  const outputBase = `cloudhouse-finance-${version}-setup`;
  run(iscc, [
    "/Q",
    `/DAppId=${appIdFor(slug)}`,
    `/DAppName=${APP_NAME}`,
    `/DAppVersion=${version}`,
    // The installed file keeps its per-business name, which nobody sees: WebView2 keeps the app's saved data
    // (sign-in, business key, offline copy) in %APPDATA%<exe name>, and Windows firewall rules name the exe's path.
    `/DExeName=${slug}-finance.exe`,
    // the shortcuts an older, business-branded install made, removed on upgrade
    `/DLegacyName=${branding ? branding.name : APP_NAME}`,
    `/DSourceExe=${exePath}`,
    `/DOutputDir=${dist}`,
    `/DOutputBase=${outputBase}`,
    `/DIconFile=${icon}`,
    path.join(winDir, "installer.iss"),
  ], { shell: false });
  fs.rmSync(icon, { force: true });
  return `${outputBase}.exe`;
}

function stageAssets() {
  const assets = path.join(root, "desktop", "assets");
  for (const entry of fs.readdirSync(assets)) {
    if (entry !== ".gitkeep") fs.rmSync(path.join(assets, entry), { recursive: true, force: true });
  }
  fs.cpSync(path.join(root, "dist-desktop"), assets, { recursive: true });
}

async function main() {
  run("node", [path.join(__dirname, "build-desktop.cjs")]);
  stageAssets();
  const branding = await resolveTenant();

  const dist = path.join(root, "dist");
  fs.mkdirSync(dist, { recursive: true });
  // Every download is named after the app; the business is the feed folder it is uploaded to, not the file name.
  const file = `cloudhouse-finance-${version}-win.exe`;
  const target = path.join(dist, file);

  const ldflags = `-H windowsgui -s -w -X main.version=${version} -X main.updateURL=${updateUrl(branding?.slug)} -X main.contentUpdateURL=${contentUrl()} -X main.buildTime=${Math.floor(Date.now() / 1000)} -X main.tenantSlug=${branding?.slug || ""}`;
  run("go", ["build", "-tags", "desktop,production", "-ldflags", `"${ldflags}"`, "-o", `"${target}"`, "."], {
    cwd: path.join(root, "desktop"),
    env: { ...process.env, GOOS: "windows", GOARCH: "amd64", CGO_ENABLED: "0" },
  });

  const bytes = fs.readFileSync(target);
  const manifest = {
    version,
    file,
    sha512: crypto.createHash("sha512").update(bytes).digest("hex"),
    size: bytes.length,
  };
  fs.writeFileSync(path.join(dist, "latest.json"), JSON.stringify(manifest, null, 2));

  console.log(`built ${file}`);
  const setup = buildInstaller(target, dist, branding);
  if (setup) console.log(`built ${setup}`);
}

main();
