// Runs CI's jobs that never got a machine again (.github/workflows/rerun-unacquired.yml).
//
// GitHub gives up on a job it finds no runner for after 15 to 20 minutes and
// cancels it ("The job was not acquired by Runner"). None of its steps ran, so
// nothing was tested, yet the run fails. macOS runners are the scarce ones.
//
// This is not a retry of a failure. It acts only when every job that did not
// succeed was left without a machine; one job that failed, timed out or was
// cancelled for any other reason, and it does nothing.
import { pathToFileURL } from 'node:url';

/** The attempts a run gets in all, its first included. */
export const MAX_ATTEMPTS = 4;
/** CI's last job: it only sums up the others, so it fails with them. */
export const SUMMARY_JOB = 'ci';
/** The only workflow, and the only events, whose runs may run again. */
export const WORKFLOW = '.github/workflows/ci.yml';
export const EVENTS = ['push', 'workflow_dispatch', 'pull_request'];

/**
 * A pull request's run from a fork is left to its author: rerunning it is
 * harmless (it keeps the fork's restricted token), but it spends this
 * repository's scarce macOS machines on code nobody here pushed.
 */
const fromFork = run => run.event === 'pull_request' && run.head_repository?.full_name !== run.repository?.full_name;

export const notAcquired = (job, annotations) => job.conclusion === 'cancelled'
  && !job.steps?.length
  && annotations.some(note => /^The job was not acquired by Runner\b/.test(note.message || ''));

/**
 * Whether to run `run`'s unacquired jobs again, and why. `newer` are the runs
 * started after it on its branch, whatever their state: they share its concurrency group, where a
 * rerun would take the place of one still waiting.
 */
export function decide(run, jobs, annotationsOf, newer) {
  if (run.status !== 'completed' || run.conclusion !== 'failure') return { rerun: false, why: `the run is ${run.conclusion || run.status}` };
  // GitHub may add the ref: `.github/workflows/ci.yml@main`.
  if (run.path?.split('@')[0] !== WORKFLOW || !EVENTS.includes(run.event)) return { rerun: false, why: `not for ${run.path} on ${run.event}` };
  if (fromFork(run)) return { rerun: false, why: `a pull request from a fork (${run.head_repository?.full_name || 'unknown'})` };
  const others = jobs.filter(job => !(job.name === SUMMARY_JOB && job.conclusion === 'failure') && job.conclusion !== 'success' && job.conclusion !== 'skipped');
  if (!others.length) return { rerun: false, why: 'no job was left without a machine' };
  const failed = others.filter(job => !notAcquired(job, annotationsOf(job)));
  if (failed.length) return { rerun: false, why: `not only missing machines: ${failed.map(job => `${job.name} (${job.conclusion})`).join(', ')}` };
  if (run.run_attempt >= MAX_ATTEMPTS) return { rerun: false, why: `still no machine after ${run.run_attempt} attempts: ${others.map(job => job.name).join(', ')}` };
  if (newer.length) return { rerun: false, why: `a newer run replaces it: ${newer[0].id}` };
  return { rerun: true, why: `no machine for ${others.map(job => job.name).join(', ')} (attempt ${run.run_attempt} of ${MAX_ATTEMPTS})` };
}

/** Reads the run, decides, and reruns. `request(method, path)` calls the GitHub API and returns its JSON. */
export async function rerunUnacquired(repository, runId, request) {
  const base = `/repos/${repository}/actions`;
  const run = await request('GET', `${base}/runs/${runId}`);
  const jobs = [];
  for (let page = 1; ; page++) {
    const listed = await request('GET', `${base}/runs/${runId}/attempts/${run.run_attempt}/jobs?per_page=100&page=${page}`);
    jobs.push(...listed.jobs);
    if (!listed.jobs.length || jobs.length >= listed.total_count) break;
  }
  const notes = new Map();
  for (const job of jobs) if (job.conclusion === 'cancelled') notes.set(job.id, await request('GET', `/repos/${repository}/check-runs/${job.id}/annotations`));
  const recent = await request('GET', `${base}/workflows/${run.workflow_id}/runs?branch=${encodeURIComponent(run.head_branch)}&per_page=30`);
  // A pull request's runs have a concurrency group of their own (ci.yml:
  // its number), apart from the branch's pushes: newer means newer in the
  // run's own group.
  const pullRequest = run.event === 'pull_request';
  const newer = recent.workflow_runs.filter(other => other.run_number > run.run_number && (other.event === 'pull_request') === pullRequest);
  const decision = decide(run, jobs, job => notes.get(job.id) || [], newer);
  if (decision.rerun) await request('POST', `${base}/runs/${runId}/rerun-failed-jobs`);
  return decision;
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const { GITHUB_REPOSITORY, GITHUB_API_URL = 'https://api.github.com', GH_TOKEN, RUN_ID } = process.env;
  if (!GITHUB_REPOSITORY || !GH_TOKEN || !/^\d+$/.test(RUN_ID || '')) throw new Error('GITHUB_REPOSITORY, GH_TOKEN and a numeric RUN_ID are required');
  const request = async (method, path) => {
    const response = await fetch(GITHUB_API_URL + path, { method, headers: { accept: 'application/vnd.github+json', authorization: `Bearer ${GH_TOKEN}`, 'x-github-api-version': '2022-11-28' }, signal: AbortSignal.timeout(30_000) });
    if (!response.ok) throw new Error(`${method} ${path}: HTTP ${response.status} ${(await response.text()).slice(0, 300)}`);
    const text = await response.text();
    return text ? JSON.parse(text) : undefined;
  };
  const decision = await rerunUnacquired(GITHUB_REPOSITORY, RUN_ID, request);
  console.log(`${decision.rerun ? 'Running again' : 'Left as it is'}: ${decision.why}`);
}
