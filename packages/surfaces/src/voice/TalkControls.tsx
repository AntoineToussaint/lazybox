import type { AgentEvent } from '@lazybox/protocol';
import { requestSummary } from '../attention';
import { acceptsSpeaker, focus, onQuietMicrophoneRequest, quickEnabled, quickKey, useFloorValue, write, type Speaker } from './voice-floor';
import { cloudVoices } from './cloud-speech';
import { useEffect, useRef, useState } from 'react';
import type { SpeechVoice, ViewStateStore } from '@lazybox/platform';
import { useRunner } from '../RunnerContext';
import { speakableText } from './voice-model';
import { cancelDictation, readAloud, startDictation, pendingSpeechKey, synthesizer, yieldQuietTalk, workspaceVoice, saveWorkspaceVoice, useVoicePreferences, useVoiceState } from './voice-session';
import { wisprRecognizer } from './wispr-recognizer';

export function TalkControls({ pending, speaker, conversation, sessionID, workspace, store, busy, send, exit, expanded, expand, reply, ended }: {
  pending?: AgentEvent; speaker: Speaker; conversation: string; sessionID: string; workspace: string; store?: ViewStateStore; busy: boolean; send(text: string): Promise<boolean>; exit(): void;
  expanded: boolean; expand(): void; reply: string; ended: bigint;
}) {
  useEffect(() => onQuietMicrophoneRequest(yieldQuietTalk), []);
  const selectedFocus = useFloorValue(focus);
  const allowKey = quickKey(speaker, conversation);
  const permitted = useFloorValue(() => String(quickEnabled(allowKey))) === 'true';
  const playback = useRef<AbortController | undefined>(undefined);
  const { api } = useRunner();
  const [preferences, savePreferences] = useVoicePreferences(store);
  const voice = useVoiceState();
  const [voices, setVoices] = useState<SpeechVoice[]>([]);
  useEffect(() => { void synthesizer()?.voices().then(setVoices, () => setVoices([])); }, []);
  const selectedVoice = workspaceVoice(store, workspace);
  const talkBack = preferences.talkBack ?? (preferences.readReplies !== 'off');
  const requestID = pending?.requestId;
  const summary = pending ? requestSummary(pending) : '';
  const requestNotice = pending ? `Talk paused. ${summary.replace(/[.!?]?$/, mark => mark || '.')} Review the request in the conversation.` : '';
  const [waiting, setWaiting] = useState(false);
  const [speaking, setSpeaking] = useState(false);
  const [round, setRound] = useState(0);
  const panel = useRef<HTMLDivElement>(null);
  const latest = useRef({ preferences, send, exit });
  latest.current = { preferences, send, exit };
  const seen = useRef(ended);
  const mounted = useRef(false);
  useEffect(() => {
    mounted.current = true;
    function hidden() { if (document.hidden) latest.current.exit(); }
    document.addEventListener('visibilitychange', hidden);
    return () => {
      mounted.current = false;
      document.removeEventListener('visibilitychange', hidden);
      playback.current?.abort();
    };
  }, []);
  useEffect(() => {
    if (!requestNotice) return;
    playback.current?.abort();
    setWaiting(false);
    if (!talkBack) return;
    const control = new AbortController();
    void readAloud(requestNotice, selectedVoice, api, speaker, control.signal, pendingSpeechKey(speaker, sessionID, requestID));
    return () => control.abort();
  }, [requestID, requestNotice, talkBack, selectedVoice, api, speaker.id, sessionID]);
  useEffect(() => {
    if (seen.current === ended) return;
    seen.current = ended;
    setWaiting(false);
    if (pending || !talkBack || !reply.trim()) return;
    setSpeaking(true);
    const control = playback.current = new AbortController();
    void readAloud(speakableText(reply, preferences.readReplies === 'summary' ? 'summary' : 'full'), selectedVoice, api, speaker, control.signal, sessionID + ':' + ended).finally(() => { if (mounted.current) setSpeaking(false); });
  }, [ended, reply, talkBack, selectedVoice]);
  useEffect(() => {
    if (requestNotice || waiting || busy || speaking || !acceptsSpeaker(speaker)) return;
    let live = true, ownsCapture = false;
    const current = latest.current;
    void startDictation({ mode: 'toggle', target: {
      automaticTurn: true, kind: 'composer', element: () => panel.current, available: () => live,
      preferences: () => ({ ...current.preferences, spokenCommands: false }),
      wispr: () => wisprRecognizer(api, true),
      begin: () => {
        ownsCapture = true;
        return { update() {}, end(reason, view) {
          ownsCapture = false;
          if (!live) return;
          // This run already has an outcome. A yielded startup can still
          // resolve false before React commits the next microphone attempt.
          live = false;
          if (reason !== 'stop' && reason !== 'send') { latest.current.exit(); return; }
          if (!view.text.trim()) { setRound(value => value + 1); return; }
          setWaiting(true);
          void latest.current.send(view.text).then(sent => { if (!sent && mounted.current) latest.current.exit(); });
        } };
      },
    } }).then(started => { if (!started && live && !ownsCapture) latest.current.exit(); });
    return () => { live = false; if (ownsCapture) cancelDictation(); };
  }, [api, waiting, busy, speaking, round, ended, selectedFocus, requestNotice]);
  return <div ref={panel} className="talk-panel">
    <div role="status">{requestNotice || (!acceptsSpeaker(speaker) ? 'Outside voice focus' : speaking ? (voice.reading ? 'Speaking' : 'Waiting to speak') : waiting || busy ? 'Working' : voice.phase === 'stopping' ? 'Transcribing' : voice.phase === 'listening' ? 'Listening' : 'Starting microphone…')}</div>
    {!expanded && !talkBack && reply && <p className="talk-reply">{reply}</p>}
    <div className="talk-actions">
      <label><input type="checkbox" checked={talkBack} onChange={event => {
        savePreferences({ ...preferences, talkBack: event.target.checked });
        if (!event.target.checked) { playback.current?.abort(); setSpeaking(false); }
      }}/> Talk back</label>
      {talkBack && workspace && <label>Workspace voice <select value={selectedVoice} onChange={event => saveWorkspaceVoice(store, workspace, event.target.value)}>
        <option value="">Use default voice</option>
        {voices.map(option => <option key={option.id} value={option.id}>{option.name} · {option.language}</option>)}
        <optgroup label="OpenAI · AI-generated · sends reply text">
          {cloudVoices.map(name => <option key={name} value={'openai:' + name}>{name}</option>)}
        </optgroup>
      </select></label>}
      <label><input type="checkbox" checked={permitted} onChange={event => write(allowKey, event.target.checked ? '1' : '')}/> Allow quick questions from this agent</label>
      <button type="button" onClick={expand}>{expanded ? 'Hide history' : 'Show history'}</button>
      <button type="button" onClick={exit}>End Talk</button>
    </div>
  </div>;
}
