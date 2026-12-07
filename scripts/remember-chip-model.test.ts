import test from "node:test";
import assert from "node:assert/strict";
import { create } from "@bufbuild/protobuf";
import { RememberChipSchema } from "@lazybox/protocol";
import { chipConfirmation, chipsByMessage, chipSection } from "../packages/surfaces/src/remember-chip-model.ts";

const chip = (id: string, operationId: string, extra: object = {}) => create(RememberChipSchema, { id, operationId, text: "Always run make check-release.", section: "verification", targetPath: "api/AGENTS.md", status: "offered", repositoryAvailable: true, personalAvailable: true, ...extra });

test("chips go under the message they quote; dismissed ones and ones with no choice left do not show", () => {
  const shown = chipsByMessage([
    chip("a", "op-1"),
    chip("b", "op-2", { status: "dismissed" }),
    chip("c", "op-3", { repositoryAvailable: false, personalAvailable: false }),
    chip("d", "op-4", { status: "personal", repositoryAvailable: false, personalAvailable: false }),
    chip("e", ""),
  ]);
  assert.deepEqual([...shown.keys()], ["op-1", "op-4"]);
  assert.equal(shown.get("op-1")?.id, "a");
  assert.equal(chipsByMessage(undefined).size, 0);
});

test("a decided chip says where the rule went, in Know Me's words for its section", () => {
  assert.equal(chipConfirmation(chip("a", "op", { status: "repository" })), "Proposed for api/AGENTS.md in the Lessons inbox");
  assert.equal(chipConfirmation(chip("a", "op", { status: "personal" })), "Added to Know Me · Verification");
  assert.equal(chipConfirmation(chip("a", "op", { status: "personal", section: "ask" })), "Added to Know Me · Ask me about");
  assert.equal(chipConfirmation(chip("a", "op")), "");
  assert.equal(chipSection({ section: "unknown" }), "Style");
});
