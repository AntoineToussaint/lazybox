import { conversationPermissionLabel, PERMISSION_LABELS } from './slash-commands';
import { Icon } from './Icons';
import type { ModelPresentation } from './conversation-model';
import { placeUsagePopover, useConversationContext } from './TelemetryPanel';
import { contextLevel, percentLabel } from './usage-model';
import './composer-info.css';

/**
 * The left of the message box's controls: who answers and how full their
 * context is. The agent opens the model picker and the meter opens the
 * context popover. Narrow panes keep compact labels.
 */
export function ComposerInfo({ agentName, model, sessionID, onPickModel, onPickPermissions, permission, reportedPermission }: {
  permission?: string;
  reportedPermission?: string;
  agentName: string;
  model: ModelPresentation;
  sessionID: string;
  /** The model picker (`/model`); without it the agent is plain text. */
  onPickModel?(): void;
  onPickPermissions?(): void;
}) {
  const context = useConversationContext(sessionID);
  const inherited = !permission || permission === 'inherit';
  const mode = conversationPermissionLabel(permission);
  const native = reportedPermission === 'YOLO' ? PERMISSION_LABELS.yolo : reportedPermission === 'workspaceWrite · on-request' ? 'Workspace access, asks as needed' : reportedPermission;
  const scope = inherited
    ? 'The agent uses its CLI settings. Lazybox-managed commands still follow Lazybox approval rules.'
    : 'This conversation’s setting applies to agent tools and ordinary Lazybox-managed commands.';
  const permissionHint = [scope, native && `${agentName} reported: ${native}`, onPickPermissions && 'Change permissions (/permissions)'].filter(Boolean).join('\n');
  const percent = context?.percent;
  const label = percent === undefined ? context?.tokensLabel : percentLabel(percent);
  const words = <><span className="composer-info-agent">{agentName}{model.label && ' · '}</span>{model.label && <span className="composer-info-model-name">{model.label}</span>}</>;
  return <div className="composer-info" role="group" aria-label="Agent and context">
    {onPickModel
      // tabIndex: WebKit (the desktop app) leaves buttons out of Tab unless they ask; this one is /model from the keyboard.
      ? <button type="button" tabIndex={0} className="composer-info-model" data-requested={model.requested || undefined} title={`${model.hint}\nSwitch model (/model)`} aria-label={`${model.text}: change model`} onClick={onPickModel}>{words}<Icon name="chevron" size={11}/></button>
      : <span className="composer-info-model" data-requested={model.requested || undefined} title={model.hint}>{words}</span>}
    {onPickPermissions
      ? <button type="button" tabIndex={0} className="composer-info-permission" title={permissionHint}
        aria-label={`Change permissions: ${mode}`} onClick={onPickPermissions}><Icon name="shield" size={13}/><span>{mode}</span><Icon name="chevron" size={10}/></button>
      : (permission || reportedPermission) && <span className="composer-info-permission" title={permissionHint}>{mode}</span>}
    {label && context && <button type="button" className="composer-info-context" data-level={percent === undefined ? undefined : contextLevel(percent)} popoverTarget={context.popover}
      title={`Context ${label} used · show context and cost`} aria-label={`Context ${label} used: show context and cost`}
      onClick={event => { const popover = document.getElementById(context.popover); if (popover) placeUsagePopover(popover, event.currentTarget.getBoundingClientRect(), 'below'); }}>
      {percent !== undefined && <span className="context-mini-bar composer-info-meter" aria-hidden="true" data-level={contextLevel(percent)}><i style={{ width: `${Math.max(0, Math.min(100, percent))}%` }}/></span>}
      <span className="composer-info-percent">{label}</span>
    </button>}
    {!label && <span className="composer-info-context" title="Waiting for the provider to report context usage">Context —</span>}
  </div>;
}
