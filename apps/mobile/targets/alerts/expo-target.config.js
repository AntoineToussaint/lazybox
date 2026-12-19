module.exports = config => ({
  type: 'notification-service',
  name: 'LazyboxAlerts',
  deploymentTarget: '16.0',
  entitlements: { 'keychain-access-groups': [config.extra.push.group] },
});
