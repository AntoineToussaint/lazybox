// The homepage's videos: each is a scenario (scenarios/*.scenario.ts) played on
// the real app, then encoded for the web into site/demos/ with a poster.
//
//   node scripts/site-demos.mjs                 # record every demo again, then encode
//   node scripts/site-demos.mjs agent-review    # only this one
//   node scripts/site-demos.mjs --encode-only   # encode what .cache/scenarios already holds
//
// Needs Playwright's Chromium and ffmpeg (with libx264) on PATH.
import { execFileSync } from 'node:child_process';
import { existsSync, mkdirSync, statSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

process.chdir(fileURLToPath(new URL('../', import.meta.url)));

/** The scenario, and where in it (a share of its length) the poster frame is taken. */
export const demos = [
  { name: 'every-agent', poster: 0.21 },
  { name: 'subscriptions', poster: 0.5 },
  { name: 'multi-repo-workspace', poster: 0.3 },
  { name: 'agent-review', poster: 0.5 },
  { name: 'inbox-on-phone', poster: 0.3, width: 780 },
  { name: 'orchestrator-plan', poster: 0.45 },
  { name: 'pr-checks-loop', poster: 0.5 },
  { name: 'start-from-issue', poster: 0.3 },
  { name: 'track-artifact', poster: 0.6 },
  { name: 'command-output', poster: 0.5 },
];

if (import.meta.url === 'file://' + process.argv[1]) {
  const args = process.argv.slice(2);
  const encodeOnly = args.includes('--encode-only');
  const names = args.filter(arg => !arg.startsWith('--'));
  const unknown = names.filter(name => !demos.some(demo => demo.name === name));
  if (unknown.length) throw new Error('Not a homepage demo: ' + unknown.join(', '));
  const ffmpeg = process.env.FFMPEG || 'ffmpeg';
  mkdirSync('site/demos', { recursive: true });
  for (const demo of demos.filter(d => !names.length || names.includes(d.name))) {
    const source = `.cache/scenarios/${demo.name}.mp4`;
    if (!encodeOnly) execFileSync('npm', ['run', '-s', 'scenario', '--', demo.name, '--no-webm'], { stdio: 'inherit' });
    if (!existsSync(source)) throw new Error(`${source} is missing: record it first (without --encode-only).`);
    const seconds = Number(execFileSync(ffmpeg.replace(/ffmpeg$/, 'ffprobe'), ['-v', 'error', '-show_entries', 'format=duration', '-of', 'csv=p=0', source], { encoding: 'utf8' }));
    const scale = `scale=${demo.width || 1600}:-2`;
    const quiet = ['-hide_banner', '-loglevel', 'error', '-y'];
    // H.264 plays everywhere a browser does; faststart lets it begin before it has all arrived.
    execFileSync(ffmpeg, [...quiet, '-i', source, '-vf', scale, '-c:v', 'libx264', '-preset', 'slow', '-crf', '28', '-pix_fmt', 'yuv420p', '-movflags', '+faststart', '-an', `site/demos/${demo.name}.mp4`], { stdio: 'inherit' });
    execFileSync(ffmpeg, [...quiet, '-ss', String(seconds * demo.poster), '-i', source, '-frames:v', '1', '-vf', scale, '-q:v', '4', `site/demos/${demo.name}.jpg`], { stdio: 'inherit' });
    console.log(`${demo.name}: ${seconds.toFixed(0)} s, ${(statSync(`site/demos/${demo.name}.mp4`).size / 1e6).toFixed(1)} MB`);
  }
}
