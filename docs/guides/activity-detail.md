# Activity detail

An agent can run dozens of commands between two sentences. **Activity detail**
decides how much of that a conversation shows. Nothing is ever lost: every call
stays in the conversation's history and in **Activity** (chat header).

| Mode | What you see |
| --- | --- |
| **Quiet** (default) | The agent's prose, its questions and approvals, and its edits. A whole turn's calls are one line — *Worked for 2m 10s · 15 steps · 1 failed* — expandable. |
| **Verbose** | Every call on its own line, with the full command. |

Quiet counts failures in the turn summary. Expand it to inspect the failed command and its output. Edits, the live plan, questions and approvals remain visible.

## Change it

- **For every conversation:** Settings → Chat, with a live preview.
- **For one conversation:** its ⋯ menu or a right-click on its header, or the
  command palette (*Activity detail: Quiet / Verbose / Use the default*).
- **Cycle quickly:** `]] v` switches the conversation you last clicked through
  the two modes, with a short note saying which one you are in.
- **For one answer:** use the response detail selector on its prompt. The choice survives reopening or reloading the conversation. Choose **Session** to follow the conversation setting again.

## Edits as they are written

While Claude writes a file edit, the conversation shows it as it is written,
at every activity detail: the line *Writing api/owner.go +4*, and under it the
newest changed lines, each coming in as it appears, a caret on the one being
written. An edit shows what it removes first, then what it adds. The file name
opens the file. When the call is complete the preview becomes its ordinary
line; in Verbose its changed lines stay under it.

A change that arrives whole (Codex's file changes) is revealed line by line
as it lands. With reduced motion (System Settings, or Settings → Appearance)
lines appear without animation and the caret does not blink.

The preview is never saved: reopening the conversation shows the finished
edits, and a window that was not open while an edit was written shows it once
it is complete.
