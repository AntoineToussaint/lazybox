import { useEffect, useState } from 'react';
import { Alert, Linking, Text } from 'react-native';
import { useRouter } from 'expo-router';
import { pushConfig, options, enqueue } from './alert-store';
import * as Notifications from 'expo-notifications';
import * as SecureStore from 'expo-secure-store';
import { getRandomBytes } from 'expo-crypto';
import { x25519 } from '@noble/curves/ed25519.js';
import type { RunnerClient } from '@lazybox/client-core';
import { alertSession } from '../models/alerts';
import { useRunner } from './RunnerProvider';
import { Button } from '../ui/kit';
import { useTheme } from '../ui/theme';

const encode = (bytes: Uint8Array) => btoa(String.fromCharCode(...bytes));
const read = async () => JSON.parse(await SecureStore.getItemAsync('push', options) || 'null') as { device: string; secret: string; runner: string } | null;
async function clearAlerts() {
  if (pushConfig) await SecureStore.deleteItemAsync('push', options);
}

async function register(api: RunnerClient, device: string, enable: boolean, rotated?: string) {
  if (!pushConfig) return;
  const saved = await read();
  if (!enable && saved?.device !== device) return;
  const permission = enable ? await Notifications.requestPermissionsAsync() : await Notifications.getPermissionsAsync();
  if (!permission.granted) {
    if (saved?.device === device) {
      await clearAlerts();
      await api.setPushSettings({ unsubscribe: true }, { timeoutMs: 8000 });
    }
    if (enable) Alert.alert('Notifications are off', 'Allow Lazybox in Settings → Notifications, then try again.', [
      { text: 'Cancel' }, { text: 'Open Settings', onPress: () => void Linking.openSettings() },
    ]);
    return;
  }
  const settings = await api.getPushSettings({}, { timeoutMs: 8000 });
  const runner = settings.nativeRunnerKey;
  if (!runner || !settings.nativeRegistrationTicket || (!enable && saved?.runner !== runner)) throw new Error('Gateway unavailable');
  const token = rotated || (await Notifications.getDevicePushTokenAsync()).data;
  const secret = saved?.device === device && saved.runner === runner
    ? Uint8Array.from(atob(saved.secret), c => c.charCodeAt(0)) : getRandomBytes(32);
  const response = await fetch(pushConfig.origin + '/register', {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, redirect: 'error',
    body: JSON.stringify({ Signed: settings.nativeRegistrationTicket, Token: token }),
    signal: AbortSignal.timeout(10000),
  });
  if (!response.ok) throw new Error('Registration failed');
  const { handle } = await response.json();
  if (typeof handle !== 'string' || !/^[\w-]{43}$/.test(handle)) throw new Error('Invalid registration');
  await SecureStore.setItemAsync('push', JSON.stringify({ secret: encode(secret), device, runner }), options);
  await api.setPushSettings({ nativeHandle: handle, nativePublicKey: encode(x25519.getPublicKey(secret)) }, { timeoutMs: 8000 });
}

export function AlertControls() {
  const { api, device } = useRunner();
  const theme = useTheme();
  const [status, setStatus] = useState('');
  const [busy, setBusy] = useState(false);
  const [review, setReview] = useState<boolean>();
  useEffect(() => {
    if (!api || !pushConfig) return;
    const control = new AbortController();
    void api.getPushSettings({}, { signal: control.signal, timeoutMs: 8000 })
      .then(result => setReview(result.preferences?.review ?? false)).catch(() => {});
    return () => control.abort();
  }, [api]);
  if (!pushConfig || !api || !device) return null;
  function run(job: () => Promise<void>) {
    setBusy(true);
    enqueue(job).catch(() => setStatus('Could not update notifications. Check your connection and gateway, then retry.')).finally(() => setBusy(false));
  }
  return <>
    <Button disabled={busy} label="Enable or repair notifications" onPress={() => run(async () => {
      await register(api, device.id, true);
      setStatus((await read())?.device === device.id ? 'Notifications enabled' : 'Notifications off');
    })}/>
    {review !== undefined && <Button disabled={busy} label={review ? 'Stop finished turn alerts' : 'Notify when a turn finishes'} onPress={() => run(async () => {
      const current = await api.getPushSettings({}, { timeoutMs: 8000 });
      if (!current.preferences) throw new Error('Missing preferences');
      const saved = await api.setPushSettings({ preferences: { ...current.preferences, review: !review } }, { timeoutMs: 8000 });
      setReview(saved.preferences?.review ?? false);
      setStatus('Notification preferences saved');
    })}/>}
    <Button disabled={busy} label="Send a test notification" onPress={() => run(async () => {
      await api.sendTestPush({}, { timeoutMs: 15000 });
      setStatus('Test accepted by the push service');
    })}/>
    <Button disabled={busy} label="Turn off notifications" onPress={() => run(async () => {
      await api.setPushSettings({ unsubscribe: true }, { timeoutMs: 8000 });
      await clearAlerts();
      setStatus('Notifications off');
    })}/>
    <Text style={{ color: theme.muted }}>{status}</Text>
  </>;
}

export function AlertListener() {
  const { api, device, foreground, phase } = useRunner();
  const router = useRouter();
  const id = device?.id;
  useEffect(() => {
    if (!pushConfig || !api || !id || !foreground || phase.kind !== 'ready') return;
    let active = true;
    const sync = (token?: string) => void enqueue(async () => { if (active) await register(api, id, false, token); }).catch(() => {});
    sync();
    const tokens = Notifications.addPushTokenListener(token => { if (token.type === 'ios') sync(token.data); });
    const action = (label: string) => ({ identifier: label, buttonTitle: label + '…', options: { opensAppToForeground: true, isAuthenticationRequired: true } });
    void Promise.all([
      Notifications.setNotificationCategoryAsync('approval', [action('Allow'), action('Deny')]),
      Notifications.setNotificationCategoryAsync('question', [action('Reply')]),
    ]).catch(() => {});
    // Open the current request card. All decisions require confirmation in
    // the app, including provider-specific warnings and structured answers.
    const open = async (response: Notifications.NotificationResponse) => {
      Notifications.clearLastNotificationResponse();
      try {
        const sessionId = await alertSession(api, id, response.notification.request.content.data ?? {});
        if (active && sessionId) router.navigate({ pathname: '/conversation/[id]', params: { id: sessionId } });
      } catch { if (active) Alert.alert('Could not refresh this conversation', 'Reconnect and open it from the Inbox. No answer was sent.'); }
    };
    const listener = Notifications.addNotificationResponseReceivedListener(open);
    const last = Notifications.getLastNotificationResponse();
    if (last) void open(last);
    return () => { active = false; listener.remove(); tokens.remove(); };
  }, [api, id, foreground, phase.kind, router]);
  return null;
}
