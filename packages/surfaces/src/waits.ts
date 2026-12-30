/**
 * Work that is only a wait: a command whose whole job is to wait for
 * something else to finish (CI, a deploy, another command) and then report.
 * Shown as a running command it reads as the agent working, for as long as
 * the thing it waits for takes. What the agent said the command does decides
 * ("Wait for CI on the ops branch"); with nothing said, the script does: a
 * loop that sleeps between looks, or a command whose whole job is to watch.
 */
export function waitsOnly(work: { command: string; description?: string }): boolean {
  const said = (work.description || '').trim();
  if (said) return /^(wait(s|ing)?\b|poll(s|ing)?\b|watch(es|ing)?\b|monitor(s|ing)?\b|sleep(s|ing)?\b)/i.test(said);
  const script = work.command.split('\n').map(line => line.trim()).filter(line => line && !line.startsWith('#')).join('\n');
  if (!script) return false;
  if (/\b(until|while)\b[\s\S]*?\bdo\b[\s\S]*?\bsleep\s+[\d.$]/.test(script)) return true;
  if (/^sleep\s+[\d.]+\w?\s*($|[;&\n])/.test(script)) return true;
  return /\b(gh\s+run\s+watch|gh\s+pr\s+checks\b[^\n]*--watch|kubectl\s+(wait|rollout\s+status)|lazybox\s+(items\s+)?wait)\b/.test(script);
}

/**
 * What a wait waits on, as the status says it: "CI", "a deploy", "a pull
 * request", else "a command". Read from what the agent said first, then from
 * the script, so "Wait for CI on #256" and `gh pr checks --watch` say the same.
 */
export function waitSubject(work: { command: string; description?: string }): string {
  const text = `${work.description || ''}\n${work.command}`;
  if (/\bCI\b|\bchecks?\b|\bworkflows?\b|\bpipeline\b|gh\s+run\s+(watch|view|list)|gh\s+pr\s+checks|lazybox\s+items\s+wait/i.test(text)) return 'CI';
  if (/\bdeploy(s|ed|ing)?\b|\bdeployments?\b|\brollout\b|kubectl\s+(wait|rollout)/i.test(text)) return 'a deploy';
  if (/\b(merged?|review(s|ed)?|approv(al|ed))\b|gh\s+pr\s+view/i.test(text)) return 'a pull request';
  if (/\bsub-?agents?\b/i.test(text)) return 'sub-agents';
  return 'a command';
}

type Managed = { argv?: readonly string[]; title?: string; queued?: string };
type Wait = { subject: string; target: string; merge: boolean };

/** Describe the dependency, never infer a successful check or merge from argv.
 * Only look through shell setup. A build followed by a watch is still a build. */
export function managedWait(c: Managed): Wait | undefined {
  if (c.queued) return;
  const argv = c.argv || [];
  const shell = /^(?:.*\/)?(?:ba|z)?sh$/.test(argv[0]) && /^-[a-z]*c$/.test(argv[1]);
  const raw = shell ? argv[2] : argv.length ? argv.join(' ') : c.title;
  if (!raw) return;
  const command = raw.trim().replace(/^(?:(?:set -[a-z]+|\w+=[\w.-]+|#[^\n]*)[;\n]\s*)+/, '');
  if (!/^(?:\S+\/)?(?:gh\s+(?:run\s+watch|pr\s+checks)|lazybox\s+(?:items\s+)?wait|kubectl\s+(?:wait|rollout)|sleep|until|while)\b/.test(command)
      || !waitsOnly({command})) return;
  const subject = waitSubject({command});
  const pr = command.match(/\b(?:lazybox\s+items\s+wait|gh\s+pr\s+checks)\s+#?(\d+)\b/)?.[1];
  const run = command.match(/\bgh\s+run\s+watch\s+(\d+)\b/)?.[1];
  const target = subject !== 'CI' ? subject : pr ? `CI for #${pr}` : run ? `CI run ${run}` : 'CI';
  const merge = /\bgh\s+pr\s+merge\b|\/pulls\/\d+\/merge\b|\bmergePullRequest\b/.test(command);
  return {subject, target, merge};
}

export function waitLabel(waits: Wait[]) {
  const [first] = waits;
  if (!first) return '';
  if (waits.every(w => w.target === first.target)) return 'Waiting on ' + first.target;
  if (waits.every(w => w.subject === first.subject)) return 'Waiting on ' + first.subject;
  return `Waiting on ${waits.length} commands`;
}
