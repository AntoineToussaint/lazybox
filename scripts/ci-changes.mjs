// Which checks a pull request needs beyond the fast profile, from the files it
// changes. The fast profile skips the macOS jobs and the race checks to keep
// pull requests quick; a pull request that changes what only they check runs
// them anyway. Without this, #304's Rust command-audit failure was caught only
// by a hand-run `make check-desktop`. The full profile (main, releases, manual
// runs) runs everything regardless.
//
//   node scripts/ci-changes.mjs <base> <head>   prints key=value lines for $GITHUB_OUTPUT
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

// What each check reads; the workflow and the Makefile drive all of them.
const always = [/^\.github\/workflows\/ci\.yml$/, /^Makefile$/, /^scripts\/ci-changes\.mjs$/];

export const rules = {
  // make check-desktop: the Tauri crate, the snippet helper, nextest's deadline.
  desktop: [/^apps\/desktop\/src-tauri\//, /^tools\/lazybox-snippets\//, /^\.config\/nextest\.toml$/, /^rust-toolchain(\.toml)?$/],
  // make test-environments: the launcher and release scripts its suites cover (macOS only).
  launcher: [
    /^scripts\/(environments|managed-build|runner-service|runner-restart|runner-command|release-gates|user-config|export-check|check-private|rerun-unacquired|relocate-environments|go-test-guard)(\.test)?\.mjs$/,
    /^scripts\/release\//,
  ],
  // make test-outlive: the race-checked packages agents and commands outlive a Runner restart through.
  race: [/^services\/runner\/code\/internal\/(sessionhost|redact|processguard|agent|runner)\//],
};

/** The checks a change to `files` needs, beyond the fast profile. */
export function selected(files) {
  const needs = {};
  for (const [check, patterns] of Object.entries(rules)) {
    needs[check] = files.some(file => always.some(p => p.test(file)) || patterns.some(p => p.test(file)));
  }
  return needs;
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const [base, head] = process.argv.slice(2);
  if (!base || !head) throw new Error('usage: ci-changes.mjs <base> <head>');
  const files = execFileSync('git', ['diff', '--name-only', base, head], { encoding: 'utf8' }).split('\n').filter(Boolean);
  for (const [check, needed] of Object.entries(selected(files))) console.log(`${check}=${needed}`);
}
