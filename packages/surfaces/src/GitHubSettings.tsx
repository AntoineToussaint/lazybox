import { MailboxSettings, ReleaseWatchSettings } from './Mailbox';
import { GitHubAccountActions, GitHubConnect, useGitHubConnection, type GitHubHost } from './GitHubConnection';

/** Settings → Integrations: the GitHub connection, and what it adds to the Inbox. */
export function GitHubSettings(props: GitHubHost & { onConnectionChange?(): void }) {
  const github = useGitHubConnection(props);
  const { connected, personal, connection } = github;
  return <section className="github-settings" aria-label="GitHub connection">
    <div className="subscriptions-heading"><div><h2>GitHub</h2>{!connected && <p>Discover and prepare repositories.</p>}</div>{connected && <span className="github-connected">Connected as {connection!.login}</span>}</div>
    {connected && <p>{personal ? 'Connected with a personal token.' : 'GitHub App access: only repositories allowed by its installations. This can be less than your personal GitHub access.'}</p>}
    {connected && <div className="github-inbox-options">
      {personal && <MailboxSettings/>}
      <ReleaseWatchSettings/>
    </div>}
    <GitHubConnect github={github}/>
    <GitHubAccountActions github={github}/>
  </section>;
}
