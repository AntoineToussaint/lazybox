import assert from 'node:assert/strict';
import { test } from 'node:test';
import { chromium } from 'playwright-core';
import { fillLoginField } from './login-fill.js';

test('fills the focused login field only on the approved HTTPS site', async () => {
  const browser = await chromium.launch();
  try {
    const page = await browser.newPage();
    const origin = 'https://login.example';
    await page.route('**/*', route => route.fulfill({contentType:'text/html', body:'<form><input type=email><input type=password></form>'}));
    await page.goto(origin);
    const email = page.locator('[type=email]');
    const password = page.locator('[type=password]');
    const request = {origin, field:'password' as const, value:'dummy-secret'};
    await email.focus();
    await assert.rejects(fillLoginField(page, request));
    assert.equal(await email.inputValue(), '');
    await fillLoginField(page, {origin, field:'username', value:'dummy-user'});
    assert.equal(await email.inputValue(), 'dummy-user');
    await password.focus();
    await fillLoginField(page, request);
    assert.equal(await password.inputValue(), 'dummy-secret');
    await page.goto('https://other.example/');
    await password.focus();
    await assert.rejects(fillLoginField(page, request));
    assert.equal(await password.inputValue(), '');
  } finally { await browser.close(); }
});
