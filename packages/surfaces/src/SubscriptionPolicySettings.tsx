import type { ReactNode } from 'react';
import type { Extension, Profile, RunnerSettings } from '@lazybox/protocol';
import { extensionHasGrant, switchedProviders } from './extension-grants';
import { agentTitle } from './providers';
import { useRunner } from './RunnerContext';
import { useRunnerSettings } from './RunnerSettings';
import { useExtensions } from './useExtensions';
import { SettingsGroup, useNow } from './settings-parts';
import { cardStatus } from './subscription-groups';
import { comeback, subscriptionName } from './subscription-model';

// The Runner's installed-extension list is in policy precedence order (by ID).
function activePolicy(extensions: readonly Extension[], provider: string) {
  return extensions.find(ext => ext.accountPolicy?.switchOnLimit && extensionHasGrant(ext, 'switch:' + provider));
}

function includedAccounts(extension: Extension, profiles: readonly Profile[], provider: string, excluded: readonly string[]) {
  const ids = extension.accountPolicy!.accounts;
  const candidates = ids.length ? ids.flatMap(id => profiles.filter(profile => profile.id === id)) : profiles;
  return candidates.filter(profile => profile.provider === provider && profile.isolation === 'environment' &&
    !profile.tokenImported && !excluded.includes(profile.id));
}

export function SubscriptionPolicyCounts({ settings, profiles }: { settings: RunnerSettings; profiles: readonly Profile[] }) {
  const { value } = useExtensions();
  return <>{settings.automaticSwitchingProviders.map(provider => {
    if (provider === 'claude' && !settings.claudeSubscriptionSignIn) return null;
    const policy = activePolicy(value?.extensions ?? [], provider);
    if (!policy) return null;
    const count = includedAccounts(policy, profiles, provider, settings.rotationExcludedProfileIds).length;
    return <p key={provider} className="usage-note">{agentTitle(provider)} automatic switching · {count} saved {count === 1 ? 'account' : 'accounts'} included.
      {count === 0 && ' No saved account matches both the policy and your account selections.'}
      {count === 1 && ' This account has no other included account to switch to.'}</p>;
  })}</>;
}

/** The saved accounts included by this policy before a conversation's own settings apply. */
export function SubscriptionPolicySettings({ extension, installed, manage }: { extension: Extension; installed: readonly Extension[]; manage(): void }) {
  const { info } = useRunner();
  const { settings, error } = useRunnerSettings();
  const now = useNow();
  const on = extension.state === 'enabled' || extension.state === 'review';
  return <SettingsGroup title="Automatic switching" description="Accounts included by this policy. Each conversation can have its own switching settings.">
    {error && <p className="settings-error" role="alert">{error}</p>}
    {switchedProviders(extension).map(provider => {
      const active = activePolicy(installed, provider);
      const included = includedAccounts(extension, info?.profiles ?? [], provider, settings?.rotationExcludedProfileIds ?? []);
      let detail: ReactNode;
      if (extension.state === 'new') detail = 'Extension approval required';
      else if (!on) detail = 'Extension disabled';
      else if (!extensionHasGrant(extension, 'switch:' + provider)) detail = 'Provider approval required';
      else if (active && active.id !== extension.id) detail = `Managed by ${active.name || active.id}`;
      else if (!settings || !info) detail = error ? 'Account details unavailable' : 'Loading account details…';
      else if (provider === 'claude' && !settings.claudeSubscriptionSignIn) detail = 'Claude subscription sign-in is off';
      else if (included.length === 0) detail = 'No included subscriptions';
      else detail = <>
        {included.map(profile =>
          <small key={profile.id}>{subscriptionName(profile, profile.id)} · {cardStatus(profile, comeback(profile, now))}</small>)}
        {included.length === 1 && <small>Include another account to continue conversations already using this one.</small>}
      </>;
      return <div key={provider} className="settings-row"><div className="settings-row-text">
        <span className="settings-row-label">{agentTitle(provider)}</span>
        {typeof detail === 'string' ? <small>{detail}</small> : detail}
      </div></div>;
    })}
    <div className="settings-row"><button type="button" onClick={manage}>Manage subscriptions</button></div>
  </SettingsGroup>;
}
