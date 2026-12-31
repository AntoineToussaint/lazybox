import {testViteCache} from './fixtures/vite-cache.mjs';
import { createServer } from "./fixtures/vite-cache.mjs";
import react from "@vitejs/plugin-react";
import { webkit, expect } from "./fixtures/playwright.mjs";
import { fileURLToPath } from "node:url";
import assert from "node:assert/strict";
import { startRunnerFixture } from "./fixtures/runner-ui.mjs";
import { collectPageErrors, drainPageErrors } from './fixtures/page-errors.mjs';
import { reviewShot } from './fixtures/review-shot.mjs';
const f = await startRunnerFixture();
const server = await createServer({...testViteCache(import.meta.url),
  configFile: false,
  root: fileURLToPath(new URL("../apps/web", import.meta.url)),
  plugins: [react()],
  server: {
    host: "127.0.0.1",
    port: 0,
    proxy: { "/lazybox.bench.v1.RunnerService/": { target: f.url } },
  },
});
let browser;
try {
  await server.listen();
  browser = await webkit.launch();
  const page = await browser.newPage({
    viewport: { width: 1200, height: 850 },
  });
  const errors = await collectPageErrors(page);
  await page.goto(
    `http://127.0.0.1:${server.httpServer.address().port}/?view=workspace#token=${f.token}`,
  );
  await page
    .getByRole("button", { name: "New workspace", exact: true })
    .click();
  const d = page.getByRole("dialog", { name: "New workspace", exact: true });
  await d
    .getByRole("button", { name: "Connections & folders", exact: true })
    .first()
    .click();
  // GitHub and folders are a dialog of their own, never inside the picker.
  const sources = page.getByRole("dialog", { name: "Connections & folders", exact: true });
  await expect(sources.getByRole("region", { name: "GitHub connection" })).toBeVisible();
  await expect(d.getByRole("region", { name: "GitHub connection" })).toHaveCount(0);
  await expect(sources.getByText("Show GitHub Mailbox in Inbox on this device")).toHaveCount(0);
  await reviewShot(page, { path: ".cache/connections-dialog.png" });
  await sources
    .getByRole("textbox", { name: "Folder to search", exact: true })
    .fill("/fixture/development");
  await sources
    .getByRole("button", { name: "Find repositories in folder", exact: true })
    .click();
  await expect(
    d.getByRole("checkbox", { name: "team/api", exact: true }),
  ).toHaveCount(1);
  assert.equal(f.library.length, 2);
  await expect(sources.getByRole("status").filter({ hasText: "in your list" })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(sources).toHaveCount(0);
  await expect(d).toBeVisible();
  await d.getByRole("checkbox", { name: "team/api", exact: true }).check();
  await expect(d.getByLabel("Workspace name", { exact: true })).toHaveValue(
    "api",
  );
  await d.getByRole("checkbox", { name: "team/api", exact: true }).uncheck();
  await d.getByRole("checkbox", { name: "team/tools", exact: true }).check();
  await expect(d.getByLabel("Workspace name", { exact: true })).toHaveValue(
    "tools",
  );
  await d.getByLabel("Workspace name", { exact: true }).fill("Tools feature");
  await d
    .getByRole("button", { name: "Create workspace", exact: true })
    .click();
  await expect(d).toHaveCount(0);
  assert.equal(f.prepared.length, 1);
  assert.equal(f.prepared[0], "github:team/tools");
  await page.reload();
  await page
    .getByRole("button", { name: "New workspace", exact: true })
    .click();
  await expect(
    d.getByRole("checkbox", { name: "team/api", exact: true }),
  ).toHaveCount(1);
  assert.equal(
    f.calls.filter((c) => c.method === "ScanRepositoryRoot").length,
    1,
  );
  const emptyChoice = d.getByRole("checkbox", { name: "Start without a repository", exact: true });
  const repository = d.getByRole("checkbox", { name: "team/api", exact: true });
  assert.ok((await emptyChoice.boundingBox()).y < (await repository.boundingBox()).y);
  await repository.check();
  await emptyChoice.check();
  await expect(repository).toBeHidden();
  await emptyChoice.uncheck();
  await expect(repository).toBeChecked();
  await emptyChoice.check();
  await d.getByLabel("Workspace name", { exact: true }).fill("Planning");
  await d
    .getByRole("button", { name: "Create workspace", exact: true })
    .click();
  await expect(d).toHaveCount(0);
  assert.equal(
    f.collections.find((c) => c.name === "Planning").members.length,
    0,
  );
  await page.getByRole("button", { name: "Settings", exact: true }).click();
  await page.getByRole("tab", { name: "Repositories", exact: true }).click();
  await page
    .getByRole("button", {
      name: "Remove team/api from suggestions",
      exact: true,
    })
    .click();
  await page
    .getByRole("button", { name: "Remove from suggestions", exact: true })
    .click();
  await expect(
    page
      .locator(".repository-browser-results")
      .getByText("team/api", { exact: true }),
  ).toHaveCount(0);
  assert.equal(
    f.collections.find((c) => c.name === "Tools feature").members.length,
    1,
  );
  assert.equal(
    f.calls.filter((c) =>
      ["ImportGitHubRepository", "AddLocalRepository"].includes(c.method),
    ).length,
    0,
  );
  const duringRequest = async (method, action) => {
    const hold = f.holdRequest(method);
    try {
      await action();
      await expect.poll(() => hold.reads).toBe(1);
      const dialog = page.locator("dialog.connections-dialog");
      await expect(dialog.getByRole("button", { name: "Done", exact: true })).toBeDisabled();
      await expect(dialog.getByRole("button", { name: /^Close / })).toBeDisabled();
      await page.keyboard.press("Escape");
      await expect(dialog).toBeVisible();
    } finally { hold.release(); }
  };
  // A folder that cannot be searched is named, and stays typed so it can be corrected.
  await page.getByRole("button", { name: "Local folders", exact: true }).first().click();
  await page.getByRole("textbox", { name: "Folder to search", exact: true }).fill("/fixture/missing");
  await duringRequest("ScanRepositoryRoot", () => page.getByRole("button", { name: "Find repositories in folder", exact: true }).click());
  await expect(page.getByRole("alert")).toContainText("unavailable");
  await expect(page.getByRole("textbox", { name: "Folder to search", exact: true })).toHaveValue("/fixture/missing");
  await page.getByRole("button", { name: "Done", exact: true }).click();
  // A chosen folder with no Git repository: the picker says so and makes it
  // one only when the person agrees (Settings → Repositories, same picker).
  await page.getByRole("button", { name: "Local folders", exact: true }).first().click();
  await page.getByRole("textbox", { name: "Folder to search", exact: true }).fill("/fixture/notes/plain");
  await page.getByRole("button", { name: "Find repositories in folder", exact: true }).click();
  const ask = page.getByRole("group", { name: "Track /fixture/notes/plain with Git?", exact: true });
  await expect(ask).toContainText("/fixture/notes/plain");
  // Not now: nothing is tracked, and the question goes away.
  await ask.getByRole("button", { name: "Not now", exact: true }).click();
  await expect(ask).toHaveCount(0);
  assert.equal(f.calls.filter((c) => c.method === "AddLocalRepository").length, 0, "nothing is tracked before the person agrees");
  // A scan clears the folder field: choose the folder again.
  await page.getByRole("textbox", { name: "Folder to search", exact: true }).fill("/fixture/notes/plain");
  await page.getByRole("button", { name: "Find repositories in folder", exact: true }).click();
  await expect(ask).toContainText("/fixture/notes/plain");
  await duringRequest("AddLocalRepository", () => ask.getByRole("button", { name: "Track with Git and add", exact: true }).click());
  await expect(ask).toHaveCount(0);
  assert.deepEqual(f.mutations.filter((m) => m.method === "AddLocalRepository").map((m) => [m.body.path, m.body.makeRepository]), [["/fixture/notes/plain", true]]);
  await expect(page.locator(".repository-browser-results").getByText("plain", { exact: true })).toHaveCount(1);
  await page.getByRole("button", { name: "Done", exact: true }).click();
  await drainPageErrors(errors);
  assert.deepEqual(errors, [], 'no page errors');
  console.log(
    "PASS shared local discovery, plain folder tracked with Git only on agreement (or Not now), deduplicated clones/worktrees, cached reload, corrected naming, explicit empty workspace, removal preserves workspaces; UI never prepares sources individually.",
  );
} finally {
  await browser?.close();
  await server.close();
  await f.close();
}
