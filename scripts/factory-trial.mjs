#!/usr/bin/env node
// Drive a disposable installation through the same CLI an operator and its agents use.
import assert from 'node:assert/strict';
import { execFileSync, spawn } from 'node:child_process';
import { once } from 'node:events';
import {
  chmodSync,
  copyFileSync,
  existsSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from 'node:fs';
import { tmpdir } from 'node:os';
import { basename, dirname, join, resolve } from 'node:path';
import { createInterface } from 'node:readline';
import { setTimeout as delay } from 'node:timers/promises';
import { fileURLToPath } from 'node:url';

const source = fileURLToPath(import.meta.url);
const goal = 'Implement add(a, b) for signed integers.';
const broken = 'export const add = (a, b) => Math.abs(a) + Math.abs(b);\n';
const solution = 'export const add = (a, b) => a + b;\n';
const verifier =
  "import assert from 'node:assert/strict'; import {add} from './add.mjs'; assert.equal(add(-7, 4), -3, 'mixed-sign addition failed'); assert.equal(add(2, 5), 7);\n";
const git = (cwd, env, ...args) =>
  execFileSync('git', ['-C', cwd, ...args], { env, encoding: 'utf8', timeout: 5000 }).trim();

function makePlan() {
  return {
    schema: 'mission-plan.v1',
    summary: goal,
    doneWhen: [
      {
        id: 'sum',
        text: 'Positive and mixed-sign sums pass',
        signoff: 'person',
        check: { member: 'math', argv: ['node', 'verify.mjs'], inputs: ['verify.mjs'], timeout: '10s' },
      },
    ],
    tasks: [
      {
        id: 'add',
        title: 'Implement addition',
        brief: goal,
        kind: 'code',
        members: ['math'],
        dependsOn: [],
        doneWhen: [{ id: 'implementation', text: 'Export add from add.mjs', signoff: 'coordinator' }],
      },
    ],
  };
}

// Only the language model is scripted. Both roles get their environment and
// assignment from the Runner, and use their own scoped CLI to submit work.
async function provider() {
  if (process.argv.includes('--version')) return console.log('codex-cli 0.100.0');
  if (!process.argv.includes('app-server')) return;
  const send = (message) => console.log(JSON.stringify(message));
  const threadId = 'trial-' + process.pid;
  let count = 0;
  for await (const line of createInterface({ input: process.stdin })) {
    const { id, method, params } = JSON.parse(line);
    if (id == null) continue;
    if (method === 'thread/start' || method === 'thread/resume') {
      send({ id, result: { thread: { id: threadId }, model: 'trial' } });
    } else if (method === 'turn/start') {
      const turn = { id: 'turn-' + ++count };
      send({ id, result: { turn } });
      send({ method: 'turn/started', params: { threadId, turn } });
      try {
        if (count === 1 && process.env.LAZYBOX_V2_MISSION) {
          assert.ok(process.env.LAZYBOX_V2_ENDPOINT, 'missing scoped CLI endpoint');
          const task = process.env.LAZYBOX_V2_TASK;
          const repair = task?.startsWith('repair-');
          if (!repair) assert.ok(JSON.stringify(params.input).includes(goal), 'missing goal in assignment');
          const cli = (args, input) =>
            execFileSync('lazybox', ['factory', ...args], { input, encoding: 'utf8', timeout: 7000 });
          cli(['board']);
          if (task) {
            if (repair) {
              const assignment = JSON.stringify(params.input);
              assert.match(assignment, /Positive and mixed-sign sums pass/);
              assert.match(assignment, /verify[.]mjs/);
              assert.match(assignment, /exit code 1/);
              assert.equal(readFileSync('math/add.mjs', 'utf8'), broken);
            } else assert.equal(task, 'add');
            assert.equal(readFileSync('math/verify.mjs', 'utf8'), verifier);
            writeFileSync('math/add.mjs', repair ? solution : broken, { flag: repair ? 'w' : 'wx' });
            git('math', process.env, 'add', 'add.mjs');
            git(
              'math',
              process.env,
              'commit',
              '-m',
              repair ? 'fix: preserve signs' : 'feat: implement addition',
            );
            cli(['report', repair ? 'Preserved both signs' : 'Exported add']);
          } else {
            cli(['plan', 'put', '-'], JSON.stringify(makePlan()));
          }
        }
        turn.status = 'completed';
      } catch (error) {
        writeFileSync(join(dirname(source), 'failure'), error.message);
        turn.status = 'failed';
      }
      send({ method: 'turn/completed', params: { threadId, turn } });
    } else send({ id, result: {} });
  }
}

async function trial() {
  const live = process.argv[2] === '--live-codex';
  assert.ok(process.argv.length === (live ? 3 : 2), 'usage: factory-trial.mjs [--live-codex]');
  const { liveGoal, validateLivePlan } = await import('./factory-live.mjs');
  if (live) {
    assert.ok(process.env.CODEX_HOME, 'Select a signed-in CODEX_HOME for the live trial');
  }
  const root = mkdtempSync(join(tmpdir(), 'factory-trial-'));
  const bin = resolve('bin');
  const providerPath = join(root, 'provider.mjs');
  const state = join(root, 'state');
  const repo = join(root, 'math');
  const endpoint = join(state, 'endpoint.json');
  const env = {
    HOME: root,
    PATH: process.env.PATH,
    TMPDIR: root,
    GIT_CONFIG_NOSYSTEM: '1',
    GIT_AUTHOR_NAME: 'Trial',
    GIT_AUTHOR_EMAIL: 'trial@example.invalid',
    GIT_COMMITTER_NAME: 'Trial',
    GIT_COMMITTER_EMAIL: 'trial@example.invalid',
  };
  let runner, stopped, interrupted;
  const interrupt = (signal) => {
    interrupted = signal;
  };
  process.on('SIGINT', interrupt);
  process.on('SIGTERM', interrupt);
  try {
    mkdirSync(repo);
    git(repo, env, 'init', '-q', '-b', 'main');
    const checks = live
      ? verifier + 'for (let a=-12; a<=12; a++) for(let b=-12; b<=12; b++) assert.equal(add(a,b),a+b);\n'
      : verifier;
    writeFileSync(join(repo, 'verify.mjs'), checks);
    if (live) {
      env.CODEX_HOME = process.env.CODEX_HOME;
      writeFileSync(join(repo, 'add.mjs'), broken);
      git(repo, env, 'add', 'add.mjs');
    }
    git(repo, env, 'add', 'verify.mjs');
    git(repo, env, 'commit', '-qm', 'test: require signed addition');
    const initial = git(repo, env, 'rev-parse', 'HEAD');
    if (!live) {
      copyFileSync(source, providerPath);
      chmodSync(providerPath, 0o700);
    }
    const config = join(root, 'runner.json');
    writeFileSync(
      config,
      JSON.stringify({
        profiles: [{ id: 'trial', provider: 'codex', isolation: 'inherited' }],
        codexBinary: live ? undefined : providerPath,
        repositories: [{ id: 'math', path: repo }],
      }),
    );
    runner = spawn(
      join(bin, 'lazybox-runner'),
      [
        'serve',
        '--keep-agents=false',
        '--state',
        state,
        '--config',
        config,
        '--worktrees',
        join(root, 'worktrees'),
        '--cli-dir',
        bin,
        '--worker',
        resolve('workers/claude-sdk/dist/main.js'),
      ],
      { cwd: root, env, stdio: ['ignore', 'ignore', 'inherit'] },
    );
    stopped = once(runner, 'close');
    if (!runner.pid) await stopped;
    const ownerEnv = { ...env, LAZYBOX_V2_ENDPOINT: endpoint };
    const cli = (args, body) =>
      JSON.parse(
        execFileSync(join(bin, 'lazybox'), ['factory', 'pilot', ...args], {
          env: ownerEnv,
          stdio: 'pipe',
          cwd: root,
          input: body && JSON.stringify(body),
          timeout: 10000,
          encoding: 'utf8',
        }),
      );
    let current;
    const started = Date.now();
    const seen = new Map();
    const requests = new Set();
    const closing = new Map();
    if (live) console.log('Private trial endpoint:', endpoint);
    function observe() {
      const listing = JSON.parse(
        execFileSync(join(bin, 'lazybox'), ['ls', '--json', '--endpoint', endpoint], {
          env,
          cwd: root,
          timeout: 5000,
          encoding: 'utf8',
        }),
      );
      const sessions = listing.workspaces.flatMap((w) => w.conversations);
      for (const id of closing.keys()) if (!sessions.some((s) => s.session === id)) closing.delete(id);
      for (const session of sessions) {
        const info = JSON.stringify([session.session, session.state, session.pending, session.fault]);
        for (const req of session.pending ?? []) requests.add(session.session + '/' + req.id);
        if (seen.get(session.session) !== info) {
          seen.set(session.session, info);
          console.log('TRIAL', info);
        }
        // Engine.Close marks a session unconfirmed while waiting for the
        // provider. A persistent fault still needs to fail the trial.
        if (session.fault === 'native_exit_unconfirmed') {
          if (!closing.has(session.session)) closing.set(session.session, Date.now());
          if (Date.now() - closing.get(session.session) < 15000) continue;
        }
        if (session.fault) throw Error(session.fault);
        closing.delete(session.session);
      }
    }
    async function wait(label, ready) {
      const deadline = live ? started + 360000 : Date.now() + 15000;
      do {
        if (interrupted) throw Error('Trial interrupted by ' + interrupted);
        if (runner.exitCode != null || runner.signalCode) throw Error('Runner exited before ' + label);
        if (existsSync(join(root, 'failure'))) throw Error(readFileSync(join(root, 'failure'), 'utf8'));
        if (current) current = cli(['show', current.id]);
        if (ready()) return console.log('PASS', label);
        if (live && current) observe();
        await delay(live ? 1500 : 100);
      } while (Date.now() < deadline);
      throw Error(
        `Timed out at ${label} (state ${current?.status}, worker ${current?.attempts?.at(-1)?.status}, check ${current?.checks?.at(-1)?.status})`,
      );
    }
    // The endpoint is published before the Connect listener starts. Only
    // retry an unavailable Runner, and only for this read-only probe.
    await wait('private Runner ready', () => {
      if (!existsSync(endpoint)) return false;
      try {
        assert.deepEqual(cli(['ls']).missions ?? [], []);
        return true;
      } catch (error) {
        if (error.status === 6) return false;
        throw error;
      }
    });
    current = cli(['create', '-'], {
      requestKey: 'trial',
      title: 'Signed addition',
      goal: live ? liveGoal : goal,
      profileId: 'trial',
      permission: 'ask',
      spendCapMicrousd: live ? '2000000' : '10000000',
      supervised: false,
      members: [{ key: 'math', repositoryId: 'math' }],
    });
    const mutate = (verb, operationId, body) =>
      cli([verb, '-'], {
        missionId: current.id,
        operationId,
        expectedGeneration: current.generation,
        ...body,
      });
    const act = (action, body = {}) => mutate('act', action + '-' + current.generation, { action, ...body });
    async function attempt(taskId) {
      act('start', { taskId });
      await wait(taskId + ' reported its commit', () =>
        current.attempts?.some((a) => a.taskId === taskId && a.status === 'reported'),
      );
      const attempt = current.attempts.find((a) => a.taskId === taskId);
      current = act('finish', {
        taskId,
        subjectId: attempt.id,
        manifestDigest: attempt.manifestDigest,
        note: 'Implementation submitted for verification',
      });
      act('candidate');
      await wait('assembled delivery', () => current.candidate?.status === 'ready');
      const subject = { subjectId: current.candidate.id, manifestDigest: current.candidate.manifestDigest };
      const receipt = cli(['check', '-'], {
        missionId: current.id,
        operationId: 'check-' + taskId,
        ...subject,
        criterion: 'sum',
      });
      await wait('check finished', () =>
        current.checks?.some((c) => c.id === receipt.id && c.status !== 'requested'),
      );
      const check = current.checks.find((c) => c.id === receipt.id);
      const output = execFileSync(join(bin, 'lazybox'), ['read', '--id', check.id], {
        env: ownerEnv,
        cwd: root,
        timeout: 5000,
        encoding: 'utf8',
      });
      return { subject, check, output };
    }
    await wait('coordinator proposed a plan', () => current.proposedPlan);
    const plan = JSON.parse(current.proposedPlan.content);
    if (live) {
      console.log('Proposed task', JSON.stringify(plan.tasks[0]?.brief));
      validateLivePlan(plan, makePlan().doneWhen[0].check);
    } else assert.deepEqual(plan, makePlan());
    current = mutate('decide', 'approve', { digest: current.proposedPlan.digest, approve: true });
    const first = await attempt('add');
    if (live) {
      assert.equal(first.check.status, 'passed', first.output);
      assert.equal(first.check.manifestDigest, first.subject.manifestDigest);
      const commit = current.candidate.members[0].commit;
      assert.match(commit, /^[a-f0-9]{40,64}$/);
      assert.equal(git(repo, env, 'show', commit + ':verify.mjs'), checks.trim());
      assert.equal(git(repo, env, 'rev-parse', commit + '^'), initial);
      const files = git(repo, env, 'diff', '--name-only', initial, commit).split('\n').sort();
      assert.deepEqual(files, ['FRICTION.md', 'add.mjs']);
      const note = git(repo, env, 'show', commit + ':FRICTION.md');
      assert.ok(note.length > 0);
      console.log('Agent feedback', JSON.stringify(note.slice(0, 1600)));
      console.log(
        'Implementation',
        JSON.stringify(git(repo, env, 'show', commit + ':add.mjs').slice(0, 1000)),
      );
      act('accept', {
        ...first.subject,
        note: 'Signed sums passed with an unchanged verifier and a friction report',
      });
    } else {
      assert.equal(first.check.status, 'failed', first.output);
      assert.match(first.output, /mixed-sign addition failed/);
      assert.equal(current.candidate.status, 'repair-required');
      assert.equal(current.repairs.length, 1);
      const repair = current.repairs[0];
      assert.equal(repair.run, first.check.id);
      console.log('PASS rejected faulty output and opened a repair');
      const fixed = await attempt(repair.id);
      assert.notEqual(first.subject.manifestDigest, fixed.subject.manifestDigest);
      assert.equal(fixed.check.status, 'passed', fixed.output);
      assert.equal(fixed.check.manifestDigest, fixed.subject.manifestDigest);
      assert.ok(first.check.verifierDigest);
      assert.equal(first.check.verifierDigest, fixed.check.verifierDigest);
      act('accept', { ...fixed.subject, note: 'Repaired candidate passes both signed addition cases' });
    }
    await wait('delivery accepted', () => current.status === 'accepted');
    if (live) {
      await wait('no pending provider shutdown', () => {
        observe();
        return closing.size === 0;
      });
      console.log(
        'Trial metrics',
        JSON.stringify({
          requests: requests.size,
          elapsedMs: Date.now() - started,
          agents: seen.size,
          commit: current.candidate.members[0].commit,
        }),
      );
    }
    assert.equal(git(repo, env, 'rev-parse', 'HEAD'), initial);
    assert.equal(git(repo, env, 'status', '--porcelain'), '');
  } finally {
    if (runner?.pid && runner.exitCode == null) {
      runner.kill('SIGTERM');
      const timer = setTimeout(() => runner.kill('SIGKILL'), 5000);
      try {
        await stopped;
      } finally {
        clearTimeout(timer);
      }
    }
    process.off('SIGINT', interrupt);
    process.off('SIGTERM', interrupt);
    rmSync(root, { recursive: true, force: true });
  }
}

if (basename(source) === 'provider.mjs') await provider();
else await trial();
