import test from "node:test";
import assert from "node:assert/strict";
import { create } from "@bufbuild/protobuf";
import { AgentEventSchema, SessionSchema } from "@lazybox/protocol";
import { profileProposalLabel, profileProposalOf, profileProposalSummary } from "../packages/surfaces/src/profile-proposal-model.ts";
import { deriveAttention } from "../packages/surfaces/src/attention.ts";
import { liveStatus } from "../packages/surfaces/src/live-status.ts";
import { rowPlan } from "../packages/surfaces/src/remote/row-plan.ts";
import { requestView } from "../apps/mobile/src/models/conversation.ts";

// As the Runner lists a waiting proposal: the proposal itself, in protojson, as provider data.
const event = (proposal: object) => create(AgentEventSchema, { type: "profile_proposal", requestId: (proposal as any).id || "about-1", text: "Add to your profile", providerDataJson: new TextEncoder().encode(JSON.stringify(proposal)) });
const proposal = { id: "about-1", field: "expertise", text: "Terraform", level: "new", evidence: "I'm new to Terraform", reason: "So agents explain it." };

test("a profile proposal reads from the pending entry the Runner lists", () => {
  const view = profileProposalOf(event(proposal));
  assert.deepEqual(view, proposal);
  assert.equal(profileProposalLabel(view), "Expertise: Terraform · New to it");
  assert.equal(profileProposalLabel(profileProposalOf(event({ id: "a", field: "communication", text: "Short answers." }))), "How to talk to you: Short answers.");
  // Malformed data reads as an entry with nothing in it, never a crash.
  const broken = profileProposalOf(create(AgentEventSchema, { type: "profile_proposal", requestId: "r", providerDataJson: new TextEncoder().encode("{") }));
  assert.equal(broken.id, "r");
  assert.equal(profileProposalLabel(broken), "Profile: ");
});

test("a waiting profile proposal needs the person, in the inbox and the status", () => {
  const session = create(SessionSchema, { id: "s", status: "running", busy: true, pending: [event(proposal)] });
  const attention = deriveAttention(session);
  assert.equal(attention.state, "needs-input");
  assert.equal(attention.reason, "Profile suggestion");
  assert.equal(attention.line, "Add to your profile? Expertise: Terraform · New to it");
  assert.equal(profileProposalSummary(event(proposal)), attention.line);
  assert.equal(liveStatus(session, Date.now()).text, "Suggests a profile entry");
});

test("on a phone a profile proposal is answered on the computer, never as an approval", () => {
  assert.equal(requestView(event(proposal)).kind, "elsewhere");
  const session = create(SessionSchema, { id: "s", status: "running", pending: [event(proposal)] });
  assert.equal(rowPlan(deriveAttention(session), true).kind, "elsewhere");
});
