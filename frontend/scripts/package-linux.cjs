const { spawnSync } = require("node:child_process");
const { feedNameFor } = require("./feed-name.cjs");
const crypto = require("node:crypto");
const fs = require("node:fs");
const path = require("node:path");
const { loadReleaseEnv } = require("./release-env.cjs");
const { fetchTenantBranding, updateUrl, contentUrl } = require("./tenant-icon.cjs");

const root = path.join(__dirname, "..");
const { version: pkgVersion } = require(path.join(root, "package.json"));
const version = process.env.RELEASE_VERSION || pkgVersion;

loadReleaseEnv(root);

function run(cmd, args, opts = {}) {
  const result = spawnSync(cmd, args, { stdio: "inherit", cwd: root, shell: cmd === "node" ? false : true, ...opts });
  if (result.status !== 0) process.exit(result.status ?? 1);
}

// The window is always CloudHouse Finance; the business only picks the update feed folder.
async function resolveTenant() {
  const apiBase = process.env.DESKTOP_API_BASE || process.env.NEXT_PUBLIC_API_BASE;
  return apiBase ? fetchTenantBranding(apiBase) : null;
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
  const file = `cloudhouse-finance-${version}-linux`;
  const target = path.join(dist, file);

  const ldflags = `-s -w -X main.version=${version} -X main.updateURL=${updateUrl(branding?.slug)} -X main.contentUpdateURL=${contentUrl()} -X main.buildTime=${Math.floor(Date.now() / 1000)} -X main.tenantSlug=${branding?.slug || ""}`;
  // webkit2_41: Wails' own build tag for Ubuntu 24.04+, which only ships webkit2gtk-4.1 (not 4.0).
  run("go", ["build", "-tags", "desktop,production,webkit2_41", "-ldflags", `"${ldflags}"`, "-o", `"${target}"`, "."], {
    cwd: path.join(root, "desktop"),
    // Wails' Linux webview binds GTK/WebKitGTK via cgo — CGO_ENABLED=0 (fine for Windows) silently
    // drops every cgo file, so the package fails to even find its own Frontend type.
    env: { ...process.env, GOOS: "linux", GOARCH: "amd64", CGO_ENABLED: "1" },
  });
  fs.chmodSync(target, 0o755);

  const bytes = fs.readFileSync(target);
  const manifest = {
    version,
    file,
    sha512: crypto.createHash("sha512").update(bytes).digest("hex"),
    size: bytes.length,
  };
  fs.writeFileSync(path.join(dist, feedNameFor("linux")), JSON.stringify(manifest, null, 2));

  console.log(`built ${file}`);
}

main();
