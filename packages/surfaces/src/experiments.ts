import type { DeveloperSettings, RunnerSettings } from '@lazybox/protocol';

export function developerActive(dev: DeveloperSettings) {
  return dev.mode === 'on' || (dev.mode === 'default' && dev.defaultEnabled);
}

export function experimentEnabled(settings: RunnerSettings | undefined, id: string) {
  if (!settings) return false;
  const dev = settings.developer;
  // Runners predating the registry already offered these two controls.
  if (!dev) return id === 'memory' || id === 'factory';
  return developerActive(dev) && dev.experiments.some(feature => feature.id === id && feature.enabled);
}
