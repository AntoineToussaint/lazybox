// Development and simulator builds need no Apple account or entitlements.
module.exports = ({ config }) => {
  const origin = process.env.LAZYBOX_MOBILE_PUSH_GATEWAY;
  const group = process.env.LAZYBOX_MOBILE_PUSH_KEYCHAIN_GROUP;
  const mode = process.env.LAZYBOX_MOBILE_APNS_ENVIRONMENT;
  if (!origin && !group && !mode) return config;
  if (!origin || !/^https:\/\//.test(origin) || new URL(origin).origin !== origin ||
      !group || !/^[A-Z0-9]+\.ai\.lazybox\.mobile\.alerts$/.test(group) ||
      !['development', 'production'].includes(mode)) throw new Error('Incomplete native alert configuration');
  config.extra = { ...config.extra, push: { origin, group } };
  config.ios.entitlements = { ...config.ios.entitlements, 'keychain-access-groups': ['$(AppIdentifierPrefix)$(CFBundleIdentifier)', group] };
  config.plugins.push(['expo-notifications', { mode }], '@bacons/apple-targets');
  return config;
};
