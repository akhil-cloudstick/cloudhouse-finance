// Extends app.json. APP_VARIANT=development (set in eas.json) installs side by side
// with the production app by using a ".dev" id suffix. Preview/production keep the plain id.
// extra.releaseVersion is expo.version, the number the in-app update check compares with the latest.json the GitHub
// build publishes (src/common/utils/app-update.ts).
const isDev = process.env.APP_VARIANT === "development";
// The eas.json production profile sets STORE_BUILD=true: App Store / Play builds update through the store, so they
// carry no in-app updater (extra.storeBuild turns it off in app-update.ts) and no permission to install APKs.
const IS_STORE_BUILD = process.env.STORE_BUILD === "true";
const INSTALL_PACKAGES = "android.permission.REQUEST_INSTALL_PACKAGES";

function forStore(config) {
  if (!IS_STORE_BUILD) return config;
  return {
    ...config,
    extra: { ...config.extra, storeBuild: true },
    android: {
      ...config.android,
      permissions: (config.android.permissions ?? []).filter((permission) => permission !== INSTALL_PACKAGES),
      blockedPermissions: [...(config.android.blockedPermissions ?? []), INSTALL_PACKAGES],
    },
  };
}

module.exports = ({ config }) => forStore({
  ...config,
  name: isDev ? `${config.name} (Dev)` : config.name,
  scheme: isDev ? `${config.scheme}-dev` : config.scheme,
  extra: { ...config.extra, releaseVersion: config.version },
  ios: {
    ...config.ios,
    bundleIdentifier: isDev
      ? `${config.ios.bundleIdentifier}.dev`
      : config.ios.bundleIdentifier,
  },
  android: {
    ...config.android,
    package: isDev ? `${config.android.package}.dev` : config.android.package,
  },
});
