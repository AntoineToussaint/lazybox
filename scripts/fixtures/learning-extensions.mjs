import { createHash } from 'node:crypto';
import { expect } from './playwright.mjs';

export async function checkCompoundLearningPage(page, fixture) {
  const content = 'Add the retry regression to the repository verification guide.';
  const { id } = fixture.artifacts.agentPut({ collectionId: 'alpha', sessionId: 'alpha-session', kind: 'report', title: 'Archive review for retry handling', content });
  // PublishReview assigns a stable ID from the archive event, unlike ordinary artifacts.
  const reviews = fixture.artifacts.artifacts;
  const entry = reviews.get(id);
  const archiveId = 'archive-' + createHash('sha256').update('archive-retry-fixture').digest('hex');
  reviews.delete(id);
  entry.meta.id = archiveId;
  reviews.set(archiveId, entry);
  const card = page.getByRole('list', { name: 'Extension catalog' }).locator('li').filter({ has: page.getByText('Compound Engineering', { exact: true }) });
  await card.getByRole('button', { name: 'Install', exact: true }).click();
  await page.getByRole('dialog', { name: 'Allow Compound Engineering?' }).getByRole('button', { name: 'Allow and turn on' }).click();
  const region = page.getByRole('region', { name: 'Compound Engineering reviews' });
  await region.getByLabel('Workspace').selectOption('beta');
  await expect(region).toContainText('An archive with no new lesson creates no proposal');
  await region.getByLabel('Workspace').selectOption('alpha');
  await region.getByRole('button', { name: 'Archive review for retry handling' }).click();
  await expect(region).toContainText(content);
  await region.getByRole('button', { name: 'Back to archive reviews' }).click();
  await expect(region.getByRole('button', { name: 'Archive review for retry handling' })).toBeVisible();
  await page.getByRole('button', { name: 'Back to extensions' }).click();
}
