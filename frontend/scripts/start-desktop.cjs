const { spawn, spawnSync } = require("node:child_process");
const http = require("node:http");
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
loadReleaseEnv(root, true);

const port = 3004;
const devURL = `http://localhost:${port}`;
const backend = (process.env.BACKEND_ORIGIN || "http://localhost:8090").replace(/\/+$/, "");
const apiBase = process.env.DESKTOP_API_BASE || process.env.NEXT_PUBLIC_API_BASE || `${backend}/api/v1`;

function isUp() {
  return new Promise((resolve) => {
    const req = http.get(devURL, (res) => {
      res.resume();
      resolve(true);
    });
    req.on("error", () => resolve(false));
    req.setTimeout(2000, () => {
      req.destroy();
      resolve(false);
    });
  });
}

function stop(child) {
  if (child && child.pid) spawnSync("taskkill", ["/pid", String(child.pid), "/T", "/F"], { stdio: "ignore" });
}

function run(cmd, args, opts = {}) {
  const result = spawnSync(cmd, args, { stdio: "inherit", cwd: root, shell: true, ...opts });
  if (result.status !== 0) process.exit(result.status ?? 1);
}

async function main() {
  // The window is always CloudHouse Finance (icon + title); the business only picks the update feed and the
  // single-instance lock. `go run` links the same .syso resource file as a real build, so rebuild it here too.
  const branding = await fetchTenantBranding(apiBase);
  try {
    await generateDefaultIcon(root);
    regenerateWindowsResource(root, run);
  } catch (err) {
    console.warn(`Could not rebuild the app icon (${err.message}) — the taskbar keeps the icon already on disk.`);
  }

  // Its own dev server and distDir, so it never fights `npm run dev` for the lock on .next.
  // DESKTOP_TENANT names the business inside the window too (its sign-in, logo and name), same as build-desktop.cjs.
  // A live server (BACKEND_ORIGIN=https://<code>.cloudhousefinance.com) only allows the installed app's origin, so
  // the dev window reaches it through Next's own /api/v1 proxy (next.config.ts) instead of calling it directly.
  const remote = !/^https?:\/\/(localhost|127\.0\.0\.1)(:|\/|$)/i.test(backend) && !process.env.DESKTOP_API_BASE;
  const env = {
    ...process.env,
    DESKTOP_BUILD: "1",
    NEXT_PUBLIC_API_BASE: remote ? "/api/v1" : apiBase,
    NEXT_PUBLIC_DESKTOP_TENANT: (process.env.DESKTOP_TENANT || "").trim().toLowerCase(),
  };

  let next = null;
  if (!(await isUp())) {
    next = spawn("npx", ["next", "dev", "-p", String(port)], { cwd: root, stdio: "inherit", shell: true, env });
    while (!(await isUp())) await new Promise((r) => setTimeout(r, 1000));
  }

  // The real version and build time too, so dev only offers an update that is actually higher than this build.
  const version = require(path.join(root, "package.json")).version;
  // Real feed URLs even in dev, so testing the update popup/badge doesn't need a packaged build.
  const ldflags = `-X main.version=${version} -X main.buildTime=${Math.floor(Date.now() / 1000)} -X main.updateURL=${updateUrl(branding?.slug)} -X main.contentUpdateURL=${contentUrl()} -X main.tenantSlug=${branding?.slug || ""}`;
  const shell = spawn("go", ["run", "-tags", "desktop,dev", "-ldflags", `"${ldflags}"`, "."], {
    cwd: path.join(root, "desktop"),
    stdio: "inherit",
    shell: true,
    env: { ...env, DESKTOP_DEV_URL: devURL },
  });

  shell.on("exit", (code) => {
    stop(next);
    process.exit(code ?? 0);
  });
  process.on("SIGINT", () => {
    stop(shell);
    stop(next);
    process.exit(0);
  });
}

main();
