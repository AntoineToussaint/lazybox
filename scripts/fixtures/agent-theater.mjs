// Synthetic code-review workload, shared by the UI gate and visual review.
export function theaterAgents(now = Date.now()) {
  const areas = ['parser', 'transport', 'permissions', 'desktop', 'sessions', 'extensions'];
  return Array.from({ length: 48 }, (_, i) => {
    const area = areas[i % areas.length];
    const status = i < 12 ? 'running' : i < 15 ? (i === 14 ? 'waiting_approval' : 'waiting_input') : i < 17 ? 'failed' : i < 47 ? 'done' : 'unknown';
    const name = i === 12 ? 'Choose parser compatibility policy' : i === 13 ? 'Confirm transport retry behavior' : i === 14 ? 'Approve permission migration' : i === 15 ? 'Repair desktop packaging failure' : i === 16 ? 'Investigate session reconnect failure' : `${i < 12 ? 'Review' : 'Verify'} ${area} · case ${i + 1}`;
    return {
      id: `review-${i}`, parentId: i === 1 ? 'review-0' : i === 2 ? 'review-1' : 'root', name, status,
      agentType: 'reviewer', phase: status === 'running' ? 'tool' : '', tool: status === 'running' ? 'Read' : '',
      brief: `Review ${area} behavior in case ${i + 1}. Check the implementation and existing regression tests; report a concrete finding with its file and reproduction steps.`,
      detail: status === 'running' ? `Reading ${area} tests and checking error handling.` : status === 'waiting_approval' ? 'The permission migration needs your approval before proceeding.' : status === 'waiting_input' ? (i === 12 ? 'Should legacy parser input remain supported, or can this release reject it?' : 'Should a disconnected transport retry automatically or wait for the caller?') : '',
      outcome: status === 'done' ? `Verified ${area} case ${i + 1}: the existing regression test covers the expected behavior.` : status === 'failed' ? `${area} verification failed. The test process exited before producing a result; inspect the recorded transcript for the command output.` : '',
      tokens: status === 'unknown' ? 0 : (i + 1) * 900, toolUses: status === 'unknown' ? 0 : i + 1,
      turnStartedAtUnixMillis: status === 'unknown' ? 0 : now - (i + 2) * 60000,
      turnEndedAtUnixMillis: ['done', 'failed'].includes(status) ? now - 60000 : 0,
    };
  });
}

export function theaterOperations(child, now = Date.now()) {
  return [
    ['root', 'git', 'git status', 'completed'],
    [child, 'local', 'npm dev', 'requested'],
    ['root', 'delivery', 'gh pr', 'completed'],
    [child, 'devbox', 'devbox status', 'completed', 'Platform namespace · 2 of 3 workloads ready'],
    [child, 'run', 'go test', 'failed'],
  ].map(([agentId, station, label, state, observation], i) => ({
    agentId, station, label, state, observation, sequence: i + 1, atUnixMillis: now - (5 - i) * 10000,
  }));
}
