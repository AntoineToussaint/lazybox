import type { RunnerClient } from '@lazybox/client-core';
import { removeAlerts } from '../models/alerts';
import Constants from 'expo-constants';
import { Platform } from 'react-native';
import * as SecureStore from 'expo-secure-store';

export const pushConfig = Platform.OS === 'ios' && Number.parseInt(String(Platform.Version)) >= 17
  ? Constants.expoConfig?.extra?.push as { origin: string; group: string } | undefined : undefined;
export const options = { accessGroup: pushConfig?.group, keychainService: 'lazybox.alerts', keychainAccessible: SecureStore.AFTER_FIRST_UNLOCK_THIS_DEVICE_ONLY };
// Serialize token changes, foreground repairs and explicit opt-out.
let pending = Promise.resolve();
export function enqueue(job: () => Promise<void>) {
  const result = pending.then(job);
  pending = result.catch(() => {});
  return result;
}
export async function forgetAlerts(api?: RunnerClient) {
  if (pushConfig) await enqueue(() => removeAlerts(api, () => SecureStore.deleteItemAsync('push', options)));
}
