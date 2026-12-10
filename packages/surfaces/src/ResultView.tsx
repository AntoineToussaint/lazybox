import { useMemo, useState, type ComponentType } from 'react';
import { Icon } from './Icons';
import { CodeBlock, RichContent } from './RichContent';
import { copyText } from './ContextMenu';
import type { FileLink } from './file-reference';
import type { OpenModifiers } from './file-links';
import { findingFixMessage, findingLocation, findingsHeader, findingText, jsonDocument, matchResultView, severityTone, severityWord, type Finding, type MatchedView, type ResultViewId } from './result-views';
import './review-agents.css';
import './result-views.css';

/** What a view can do beyond showing: open a file, put a message in the conversation's box. */
export type ResultActions = {
  openFile?(reference: FileLink, how: OpenModifiers): void;
  compose?(text: string): void;
};
type ViewProps<T> = { data: T; actions: ResultActions };

/** One finding: its severity, where, what; how it fails on request; Fix and Copy. */
function FindingRow({ finding, actions }: { finding: Finding; actions: ResultActions }) {
  const location = findingLocation(finding), tone = severityTone(finding.severity);
  return <li className="finding-row">
    <div className="finding-head">
      {finding.severity && <span className={`review-severity${tone ? ` sev-${tone}` : ''}`}>{severityWord(finding.severity)}</span>}
      {actions.openFile && finding.openable
        ? <button type="button" className="file-reference finding-file" title={`Open ${location}`} onClick={event => actions.openFile!({ path: finding.file, line: finding.line }, event)}>{location}</button>
        : <code className="finding-file">{location}</code>}
      <span className="finding-actions">
        {actions.compose && <button type="button" className="finding-action" aria-label={`Fix: ${finding.summary}`} title="Put this finding in the message box, to send to the agent" onClick={() => actions.compose!(findingFixMessage(finding))}><Icon name="send" size={12}/>Fix</button>}
        <button type="button" className="finding-action" aria-label={`Copy: ${finding.summary}`} title="Copy this finding" onClick={() => void copyText(findingText(finding), 'Copied finding')}><Icon name="copy" size={12}/>Copy</button>
      </span>
    </div>
    <p className="finding-summary">{finding.summary}</p>
    {(finding.category || finding.verdict) && <p className="finding-meta">{[finding.category, finding.verdict].filter(Boolean).join(' · ')}</p>}
    {finding.failureScenario && <details className="finding-scenario">
      <summary>Failure scenario</summary>
      <p>{finding.failureScenario}</p>
    </details>}
  </li>;
}

function FindingsView({ data, actions }: ViewProps<Finding[]>) {
  return <>
    <p className="result-view-header">{findingsHeader(data)}</p>
    {data.length > 0 && <ol className="findings-list" aria-label="Findings">
      {data.map((finding, index) => <FindingRow key={index} finding={finding} actions={actions}/>)}
    </ol>}
  </>;
}

/** Every view's renderer, by id: a view without one does not compile. */
const renderers: { [K in ResultViewId]: ComponentType<ViewProps<Extract<MatchedView, { id: K }>['data']>> } = {
  findings: FindingsView,
};

/** The one-line summary a matched result shows where a preview of its text would. */
export function resultViewSummary(view: MatchedView): string {
  return view.id === 'findings' ? findingsHeader(view.data) : '';
}

/** Matches once per text. */
export const useResultView = (text: string) => useMemo(() => text ? matchResultView(text) : undefined, [text]);

/**
 * A result shown by the view made for its shape, with the original a toggle
 * away; a result no view knows shows as it was written.
 */
export function ResultBody({ text, view, actions }: { text: string; view: MatchedView | undefined; actions: ResultActions }) {
  const [raw, setRaw] = useState(false);
  if (!view) return <RichContent text={text} onOpenFile={actions.openFile}/>;
  const Render = renderers[view.id];
  return <div className="result-view" data-view={view.id}>
    <Render data={view.data} actions={actions}/>
    <button type="button" className="subagent-link result-view-raw" aria-expanded={raw} onClick={() => setRaw(shown => !shown)}>{raw ? 'Hide raw JSON' : 'Raw JSON'}</button>
    {raw && <CodeBlock text={jsonDocument(text) ?? text} language="json" label="Result JSON"/>}
  </div>;
}
