import { useEffect, useState } from 'react';
import { Text, TextInput, View } from 'react-native';
import { CryptoDigestAlgorithm, digestStringAsync } from 'expo-crypto';
import { ConnectError, type RunnerClient } from '@lazybox/client-core';
import type { PlannedMission } from '@lazybox/protocol';
import { useRunner } from '../runner/RunnerProvider';
import { Button } from './kit';
import { space, useTheme } from './theme';

export function MissionDecisions({ api }: { api: RunnerClient }) {
  const { foreground } = useRunner();
  const [missions, setMissions] = useState<PlannedMission[]>([]);
  const [error, setError] = useState('');
  const theme = useTheme();
  useEffect(() => {
    if (!foreground) return;
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout>;
    async function poll() {
      try {
        const response = await api.listPlannedMissions({}, { signal: controller.signal });
        if (!controller.signal.aborted) {
          setMissions(
            response.missions.filter(
              (m) =>
                !m.held &&
                m.status !== 'accepted' &&
                m.status !== 'cancelled' &&
                (m.proposedPlan || m.candidate?.status === 'ready'),
            ),
          );
          setError('');
        }
      } catch (e) {
        if (!controller.signal.aborted) setError(ConnectError.from(e).rawMessage);
      }
      if (!controller.signal.aborted) timer = setTimeout(poll, 4000);
    }
    void poll();
    return () => {
      controller.abort();
      clearTimeout(timer);
    };
  }, [api, foreground]);
  if (!missions.length && !error) return null;
  return (
    <View style={{ padding: space.m, gap: space.s }}>
      <Text accessibilityRole="header" style={{ color: theme.textStrong, fontWeight: '600' }}>
        Mission decisions
      </Text>
      {error ? (
        <Text accessibilityRole="alert" style={{ color: theme.danger }}>
          {error}
        </Text>
      ) : null}
      {missions.map((m) => (
        <Decision key={m.id + '/' + (m.proposedPlan?.digest || m.candidate?.manifestDigest)} api={api} m={m} />
      ))}
    </View>
  );
}

function Decision({ api, m }: { api: RunnerClient; m: PlannedMission }) {
  const theme = useTheme();
  const [open, setOpen] = useState(false),
    [busy, setBusy] = useState(false),
    [done, setDone] = useState(false);
  const [note, setNote] = useState(''),
    [exceptions, setExceptions] = useState<Record<string, string>>({}),
    [error, setError] = useState('');
  const candidate = m.candidate,
    plan = m.proposedPlan;
  const subject = plan?.digest || candidate?.manifestDigest;
  const disabled = m.council?.state === 'open' || busy || done;
  async function decide(approve: boolean) {
    if (disabled || !subject) return;
    setBusy(true);
    setError('');
    try {
      const identity = JSON.stringify([m.id, m.generation.toString(), subject, approve, note, exceptions]);
      const operationId = await digestStringAsync(CryptoDigestAlgorithm.SHA256, identity);
      const request = { missionId: m.id, expectedGeneration: m.generation, operationId, note, exceptions };
      if (plan) await api.decideMissionPlan({ ...request, digest: subject, approve });
      else if (candidate)
        await api.actOnPlannedMission({
          ...request,
          action: 'accept',
          subjectId: candidate.id,
          manifestDigest: subject,
        });
      setDone(true);
    } catch (e) {
      setError(ConnectError.from(e).rawMessage);
    } finally {
      setBusy(false);
    }
  }
  const style = { color: theme.text };
  return (
    <View style={{ gap: space.s }}>
      <Button label={m.title} onPress={() => setOpen((v) => !v)} />
      {open && (
        <>
          <Text selectable style={style}>
            {m.goal}
          </Text>
          <Text selectable style={style}>
            {plan ? plan.content : candidate?.members.map((v) => v.key + ' @ ' + v.commit).join('\n')}
          </Text>
          {candidate?.reports.map((r) => (
            <Text selectable key={r.task} style={style}>
              {r.content}
            </Text>
          ))}
          <Text selectable style={style}>
            {subject}
          </Text>
          {m.checks
            .filter((r) => r.subjectId === candidate?.id)
            .map((r) => (
              <Text key={r.id} style={style}>
                {r.criterion} · {r.status}
              </Text>
            ))}
          {m.reviews.flatMap((r) =>
            r.findings.map((f) => (
              <Text key={r.digest + '/' + r.round + '/' + f.id} selectable style={style}>
                {f.severity} · {f.claim} · {f.citations.join(', ')}
              </Text>
            )),
          )}
          {m.requiredExceptions.map((id) => (
            <TextInput
              key={id}
              style={style}
              accessibilityLabel={'Decision for ' + id}
              placeholder={'Decision for ' + id}
              placeholderTextColor={theme.muted}
              value={exceptions[id] || ''}
              onChangeText={(v) => setExceptions((values) => ({ ...values, [id]: v }))}
            />
          ))}
          <TextInput
            style={style}
            accessibilityLabel="Decision note"
            placeholder="Decision note"
            placeholderTextColor={theme.muted}
            value={note}
            onChangeText={setNote}
          />
          {error ? (
            <Text accessibilityRole="alert" style={{ color: theme.danger }}>
              {error}
            </Text>
          ) : null}
          {done ? (
            <Text style={style}>Decision recorded</Text>
          ) : (
            <>
              <Button
                label={plan ? 'Approve plan' : 'Accept delivery'}
                disabled={
                  disabled || m.requiredExceptions.some((id) => !exceptions[id]?.trim()) || (!plan && !note.trim())
                }
                onPress={() => void decide(true)}
              />
              {plan && <Button label="Reject plan" disabled={disabled} onPress={() => void decide(false)} />}
            </>
          )}
        </>
      )}
    </View>
  );
}
