import test from 'node:test';
import assert from 'node:assert/strict';
import { decide, MAX_ATTEMPTS, rerunUnacquired } from './rerun-unacquired.mjs';

const NO_MAC = [
  { annotation_level: 'failure', message: 'The job was not acquired by Runner of type hosted even after multiple attempts' },
  { annotation_level: 'notice', message: 'Due to capacity constraints, jobs targeting macOS arm64 runners may experience longer queue times.' },
];
const run = { id: 7, run_number: 70, workflow_id: 5, head_branch: 'fix/a b', path: '.github/workflows/ci.yml', event: 'push', status: 'completed', conclusion: 'failure', run_attempt: 1 };
const ok = { id: 1, name: 'go linux', conclusion: 'success' };
const summary = { id: 2, name: 'ci', conclusion: 'failure' };
const mac = { id: 3, name: 'go (vet, test, race, launcher)', conclusion: 'cancelled', steps: [] };
const notes = job => job.id === mac.id ? NO_MAC : [];

test('a job that never got a machine runs again', () => {
  const decision = decide(run, [ok, summary, mac], notes, []);
  assert.equal(decision.rerun, true);
  assert.match(decision.why, /no machine for go \(vet/);
  // A job that needed it is skipped.
  assert.equal(decide(run, [ok, summary, mac, { id: 5, name: 'desktop', conclusion: 'skipped' }], notes, []).rerun, true);
  for (const change of [{ event: 'workflow_dispatch' }, { path: '.github/workflows/ci.yml@main' }]) assert.equal(decide({ ...run, ...change }, [mac], notes, []).rerun, true, JSON.stringify(change));
});

test('the summary job counts unless it failed: it can be the one without a machine, or cancelled', () => {
  const cancelled = { ...summary, conclusion: 'cancelled', steps: [] };
  assert.equal(decide(run, [ok, cancelled], () => NO_MAC, []).rerun, true);
  assert.equal(decide(run, [ok, mac, cancelled], notes, []).rerun, false);
});

test('a real failure is never run again, alone or beside a missing machine', () => {
  for (const conclusion of ['failure', 'timed_out', 'cancelled', 'startup_failure', 'action_required', null]) {
    const failed = { id: 4, name: 'ui 1-of-10', conclusion };
    assert.equal(decide(run, [ok, summary, failed], notes, []).rerun, false, `${conclusion} alone`);
    const beside = decide(run, [ok, summary, mac, failed], notes, []);
    assert.equal(beside.rerun, false, `${conclusion} beside`);
    assert.match(beside.why, /ui 1-of-10/);
  }
});

test('a job cancelled by a person, or once its steps had run, is not a missing machine', () => {
  assert.equal(decide(run, [mac], () => [{ message: 'The run was canceled by @someone.' }], []).rerun, false);
  assert.equal(decide(run, [mac], () => [{ message: 'Log: The job was not acquired by Runner' }], []).rerun, false);
  for (const conclusion of ['success', 'failure', 'cancelled', 'skipped', null]) assert.equal(decide(run, [{ ...mac, steps: [{ name: 'Test', conclusion }] }], notes, []).rerun, false, `step ${conclusion}`);
  for (const conclusion of ['failure', 'timed_out']) assert.equal(decide(run, [{ ...mac, conclusion }], notes, []).rerun, false, `${conclusion}, whatever its annotation`);
});

test('only a finished, failed run of CI, from a push, by hand or for a pull request', () => {
  for (const change of [{ status: 'in_progress' }, { status: 'in_progress', conclusion: null }, { conclusion: 'success' }, { conclusion: 'cancelled' }, { event: 'pull_request_review' }, { path: '.github/workflows/other.yml' }, { path: undefined }]) {
    assert.equal(decide({ ...run, ...change }, [summary, mac], notes, []).rerun, false, JSON.stringify(change));
  }
  assert.equal(decide(run, [ok, summary], notes, []).rerun, false, 'the summary alone');
});

test('the attempts are limited, and a newer run is never replaced', () => {
  assert.equal(decide({ ...run, run_attempt: MAX_ATTEMPTS - 1 }, [mac], notes, []).rerun, true);
  assert.match(decide({ ...run, run_attempt: MAX_ATTEMPTS }, [mac], notes, []).why, /still no machine after 4 attempts/);
  assert.match(decide(run, [mac], notes, [{ id: 8 }]).why, /newer run replaces it: 8/);
});

const github = ({ jobs, recent = [] }) => {
  const calls = [];
  return { calls, request: async (method, path) => {
    calls.push(`${method} ${path}`);
    if (method === 'POST') return undefined;
    if (path.includes('/annotations')) return path.includes(`/${mac.id}/`) ? NO_MAC : [];
    if (path.includes('/workflows/')) return { workflow_runs: recent };
    if (path.includes('/jobs')) { const page = Number(/&page=(\d+)/.exec(path)[1]); return { total_count: jobs.length, jobs: jobs.slice((page - 1) * 100, page * 100) }; }
    return { ...run, run_attempt: 2 };
  } };
};

test('it reads this attempt\'s jobs, every page, and runs only the failed ones again', async () => {
  const many = Array.from({ length: 100 }, (_, i) => ({ id: 100 + i, name: `ui ${i}`, conclusion: 'success' }));
  const all = github({ jobs: [...many, summary, mac], recent: [{ id: 7, run_number: 70, event: 'push' }, { id: 9, run_number: 71, event: 'pull_request' }] });
  assert.equal((await rerunUnacquired('o/r', '7', all.request)).rerun, true);
  assert.ok(all.calls.includes('GET /repos/o/r/actions/runs/7/attempts/2/jobs?per_page=100&page=2'));
  assert.deepEqual(all.calls.filter(call => call.startsWith('POST')), ['POST /repos/o/r/actions/runs/7/rerun-failed-jobs']);
  // Only this branch's runs can be newer.
  assert.ok(all.calls.includes('GET /repos/o/r/actions/workflows/5/runs?branch=fix%2Fa%20b&per_page=30'));
  // A failure on the second page is seen too.
  const failed = github({ jobs: [...many, mac, { id: 300, name: 'typos', conclusion: 'failure' }] });
  assert.equal((await rerunUnacquired('o/r', '7', failed.request)).rerun, false);
  const replaced = github({ jobs: [summary, mac], recent: [{ id: 8, run_number: 71, event: 'push' }] });
  assert.equal((await rerunUnacquired('o/r', '7', replaced.request)).rerun, false);
  for (const left of [failed, replaced]) assert.deepEqual(left.calls.filter(call => call.startsWith('POST')), []);
});

// Regression: on 2026-12-09 a pull request's macOS job never got a machine,
// and nothing ran it again: only pushes and manual runs were covered.
const repository = { full_name: 'o/r' };
const pr = { ...run, event: 'pull_request', repository, head_repository: repository };

test('a pull request\'s job that never got a machine runs again, unless the pull request comes from a fork', () => {
  assert.equal(decide(pr, [ok, summary, mac], notes, []).rerun, true);
  const fork = decide({ ...pr, head_repository: { full_name: 'someone/r' } }, [ok, summary, mac], notes, []);
  assert.equal(fork.rerun, false);
  assert.match(fork.why, /fork \(someone\/r\)/);
  assert.equal(decide({ ...pr, head_repository: undefined }, [mac], notes, []).rerun, false, 'no head repository');
  // The same rules as a push: a real failure is never run again.
  assert.equal(decide(pr, [ok, summary, mac, { id: 4, name: 'ui 1-of-10', conclusion: 'failure' }], notes, []).rerun, false);
});

test('a pull request\'s run is replaced only by a newer run of the pull request, a push\'s only by a newer push', async () => {
  const prGithub = recent => {
    const g = github({ jobs: [summary, mac], recent });
    const request = g.request;
    g.request = async (method, path) => /\/runs\/7$/.test(path) ? { ...pr, run_attempt: 2 } : request(method, path);
    return g;
  };
  // A push to the branch after it is in another concurrency group: the pull request's run still runs again.
  assert.equal((await rerunUnacquired('o/r', '7', prGithub([{ id: 8, run_number: 71, event: 'push' }]).request)).rerun, true);
  // A newer run of the pull request (a later push to it) replaces it.
  const replaced = prGithub([{ id: 9, run_number: 72, event: 'pull_request' }]);
  const decision = await rerunUnacquired('o/r', '7', replaced.request);
  assert.equal(decision.rerun, false);
  assert.match(decision.why, /newer run replaces it: 9/);
  assert.deepEqual(replaced.calls.filter(call => call.startsWith('POST')), []);
});
