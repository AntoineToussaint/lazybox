import type { ReactNode } from 'react';
import type { Extension } from '@lazybox/protocol';
import { extensionHasGrant, switchedProviders } from './extension-grants';
import { agentTitle } from './providers';
import { useRunner } from './RunnerContext';
import { useRunnerSettings } from './RunnerSettings';
import { SettingsGroup, useNow } from './settings-parts';
import { cardStatus } from './subscription-groups';
import { comeback, subscriptionName } from './subscription-model';

/** The saved accounts included by this policy before a conversation's own settings apply. */
export function SubscriptionPolicySettings({ extension, manage }: { extension: Extension; manage(): void }) {
  const { info } = useRunner();
  const { settings, error } = useRunnerSettings();
  const now = useNow();
  const policy = extension.accountPolicy!;
  const profiles = info?.profiles ?? [];
  const accounts = policy.accounts.length
    ? policy.accounts.flatMap(id => profiles.filter(profile => profile.id === id))
    : profiles;
  const on = extension.state === 'enabled' || extension.state === 'review';
  return <SettingsGroup title="Automatic switching" description="Accounts included by this policy. Each conversation can have its own switching settings.">
    {error && <p className="settings-error" role="alert">{error}</p>}
    {switchedProviders(extension).map(provider => {
      const included = accounts.filter(profile =>
        profile.provider === provider && profile.isolation === 'environment' &&
        !profile.tokenImported && !settings?.rotationExcludedProfileIds.includes(profile.id));
      let detail: ReactNode;
      if (extension.state === 'new') detail = 'Extension approval required';
      else if (!on) detail = 'Extension disabled';
      else if (!extensionHasGrant(extension, 'switch:' + provider)) detail = 'Provider approval required';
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
