import test from "node:test";
import assert from "node:assert/strict";
import { create } from "@bufbuild/protobuf";
import { CloneAnswerActivitySchema, ClonePreferenceSchema, RememberedCloneAnswerSchema } from "@lazybox/protocol";
import { activityOutcome, addPreference, answerAsPreference, editPreference, isKnowMeAnswer, itemsIn, provenance, removePreference, sectionOf, stopAnswering } from "../packages/surfaces/src/know-me-model.ts";
import { answerNote } from "../packages/surfaces/src/request-model.ts";

const item = (id: string, section: string, text: string, extra: object = {}) => create(ClonePreferenceSchema, { id, section, text, source: "written", ...extra });

test("Know Me's lists: one line per item, never twice, filed in a known section", () => {
  const items = [item("a", "style", "Prefer explicit errors.")];
  const added = addPreference(items, "testing", "  Run the narrow test\nfirst. ");
  assert.deepEqual(added.map(i => [i.section, i.text, i.source]), [["style", "Prefer explicit errors.", "written"], ["testing", "Run the narrow test first.", "written"]]);
  assert.equal(addPreference(added, "ask_when", "prefer EXPLICIT errors.").length, 2, "the same words are not added twice, whatever the section");
  assert.equal(addPreference(added, "style", "   ").length, 2);
  assert.deepEqual(itemsIn(added, "testing").map(i => i.text), ["Run the narrow test first."]);
  assert.equal(sectionOf("taste"), "style");
  const learned = addPreference([], "ask_when", "Never push without asking me.", { collectionId: "w", sessionId: "s", conversationId: "c", conversationTitle: "Fix the parser" });
  assert.deepEqual([learned[0].source, learned[0].sessionId, learned[0].conversationTitle], ["learned", "s", "Fix the parser"]);
});

test("an edit keeps where an item came from; emptied, it goes; delete removes only it", () => {
  const items = [item("a", "style", "Old words.", { source: "learned", sessionId: "s", conversationTitle: "Parser" }), item("b", "style", "Other.")];
  const edited = editPreference(items, "a", "New words.");
  assert.deepEqual([edited[0].text, edited[0].source, edited[0].sessionId], ["New words.", "learned", "s"]);
  assert.deepEqual(editPreference(items, "a", "  ").map(i => i.id), ["b"]);
  assert.deepEqual(removePreference(items, "b").map(i => i.id), ["a"]);
});

test("where an item came from reads as the person sees it", () => {
  assert.deepEqual(provenance({ source: "written", conversationTitle: "", sessionId: "" }), { text: "You wrote this", open: false });
  assert.deepEqual(provenance({ source: "learned", conversationTitle: "Fix the parser", sessionId: "s" }), { text: "Learned from “Fix the parser”", open: true });
  assert.deepEqual(provenance({ source: "learned", conversationTitle: "", sessionId: "" }), { text: "Learned from a conversation", open: false });
  assert.equal(answerAsPreference(" Which paths should tests cover? ", " The changed ones. "), "Which paths should tests cover? The changed ones.");
});

test("Don't answer this kind of question again removes what the answer rested on, and only while it is there", () => {
  const profile = { preferences: [item("p1", "style", "Use snake_case."), item("p2", "testing", "Run the narrow test.")], rememberedAnswers: [create(RememberedCloneAnswerSchema, { id: "w/key", workspace: "Alpha", question: "Naming?", answer: "camelCase" })] };
  const byPreference = create(CloneAnswerActivitySchema, { id: "clone-1", answer: "snake_case", preferenceId: "p1" });
  assert.deepEqual(stopAnswering(profile, byPreference)?.preferences.map(p => p.id), ["p2"]);
  assert.deepEqual(stopAnswering(profile, byPreference)?.forget, []);
  const reused = create(CloneAnswerActivitySchema, { id: "clone-2", answer: "camelCase", rememberedId: "w/key" });
  assert.deepEqual(stopAnswering(profile, reused), { preferences: profile.preferences, forget: ["w/key"] });
  assert.equal(stopAnswering({ ...profile, preferences: [] }, byPreference), undefined, "already gone: nothing to offer");
  assert.equal(stopAnswering(profile, create(CloneAnswerActivitySchema, { id: "ask-1", declined: true, preferenceId: "p1" })), undefined, "a question it left to the person changes nothing");
  assert.equal(activityOutcome(byPreference), "Answered snake_case");
  assert.equal(activityOutcome({ declined: true, answer: "" }), "Left to you");
});

test("an answer Know Me gave names it, under the operation its log entry has", () => {
  const note = { kind: "question" as const, questions: [{ key: "q", header: "Naming", text: "Which naming convention?" }] };
  assert.deepEqual(answerNote(note, { kind: "answer", answers: { q: ["snake_case"] }, from: "Know Me" }, "clone-abc"), { kind: "answered", answers: [{ question: "Naming", answer: "snake_case" }], from: "Know Me", operationId: "clone-abc" });
  assert.deepEqual(answerNote(note, { kind: "answer", answers: { q: ["x"] } }, "op-1"), { kind: "answered", answers: [{ question: "Naming", answer: "x" }] }, "the person's own answer links nowhere");
  assert.ok(isKnowMeAnswer("Know Me") && isKnowMeAnswer("Clone Me") && !isKnowMeAnswer("Codex") && !isKnowMeAnswer(undefined));
});
