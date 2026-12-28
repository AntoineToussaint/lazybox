import { expect } from './playwright.mjs';
import { reviewShot } from './review-shot.mjs';
import assert from 'node:assert/strict';

export async function mockDiskStorage(page) {
  const gib = 1024 ** 3;
  const at = Date.now();
  const view = {
    supported: true, total: 926*gib, free: 24*gib, scannedAt: at,
    items: [
      { key: 'go-build', label: 'Go build cache', bytes: 114*gib, path: '~/Library/Caches/go-build', note: 'Go recompiles packages on the next build.' },
      { key: 'sccache', label: 'Compiler cache', bytes: 8*gib, path: '~/Library/Caches/Mozilla.sccache', note: 'Future builds may compile more files.' },
    ],
    history: [55, 62, 78, 56, 105, 82, 114].map((size,i) => ({ at: at-(6-i)*86400000, free: (138-size)*gib, sizes: { 'go-build': size*gib }})),
  };
  const writes = [];
  await page.route('**/ManageDiskStorage', route => {
    const body = route.request().postDataJSON();
    if (body.action === 'policy') {
      writes.push(body);
      view.thresholdGib = body.thresholdGib || 0;
      view.keys = body.keys || [];
    }
    if (body.action === 'clean') writes.push(body);
    const directories = body.directory ? [{ label:'repo',path:'dev/repo',bytes:4*gib }] : [{label:'dev',path:'dev',bytes:9*gib}];
    return route.fulfill({ json: { ...view, directory: body.directory, directories } });
  });
  return writes;
}

export async function checkDiskStorage(page) {
  const writes = await mockDiskStorage(page);
  await page.reload();
  await expect(page.getByRole('textbox', {name:'Message',exact:true})).toBeEnabled();
  const panel = page.locator('.disk-studio');
  await expect(panel.getByText('24.0 GiB free')).toBeVisible();
  await panel.getByRole('button', {name:/Largest opportunity/}).click();
  await expect(panel.getByRole('checkbox',{name:/Go build cache/})).toBeChecked();
  await reviewShot(page, { path: '.cache/disk-caches.png' });
  await panel.getByRole('button',{name:'Review…'}).click();
  await expect(page.getByRole('dialog')).toContainText('Cleanup continues if you close this panel.');
  await page.getByRole('dialog').getByText('Cancel').click();
  assert.equal(writes.length,0);
  await panel.getByRole('button',{name:'Review…'}).click();
  await page.getByRole('dialog').getByRole('button',{name:'Clear caches',exact:true}).click();
  await expect.poll(() => writes.length).toBe(1);
  assert.deepEqual(writes[0].keys,['go-build']);
  await panel.getByText('Growth',{exact:true}).click();
  await panel.getByLabel('History series').selectOption('go-build');
  await expect(panel.locator('h2').last()).toHaveText('+59.0 GiB');
  await reviewShot(page,{path:'.cache/disk-growth.png'});
  await panel.getByText('Explore',{exact:true}).click();
  await panel.getByText('Measure home').click();
  await panel.getByText('dev',{exact:true}).click();
  await expect(panel.getByText('repo',{exact:true})).toBeVisible();
  await panel.getByText('Autopilot',{exact:true}).click();
  await panel.getByRole('checkbox',{name:'Compiler cache'}).check();
  await panel.getByText('Review automation…').click();
  await page.getByRole('dialog').getByRole('button',{name:'Enable Autopilot'}).click();
  await expect(panel.getByText('Turn off Autopilot')).toBeVisible();
  assert.equal(writes[1].thresholdGib,50);
  assert.deepEqual(writes[1].keys,['sccache']);
  await panel.getByText('Turn off Autopilot').click();
  await expect(panel.getByText('Autopilot · Off')).toBeVisible();
}
