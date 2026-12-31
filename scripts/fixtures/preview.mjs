import { startRunnerFixture } from './runner-ui.mjs';

// Desktop scopes saved views (including the welcome flag) by Runner identity.
// A new port or bearer alone would restore the last preview's windows.
export async function startPreviewFixture() {
  const fixture = await startRunnerFixture();
  fixture.collections.length = 0;
  fixture.sessions.length = 0;
  fixture.completeGitHub();
  fixture.runner.journalMessages = true;
  fixture.runner.exampleReply = 'Preview reply · No agent ran. Here are three small tasks to try:\n\n1. Test the empty cart.\n2. Fix the singular item label.\n3. Add a keyboard shortcut for checkout.';
  return fixture;
}
