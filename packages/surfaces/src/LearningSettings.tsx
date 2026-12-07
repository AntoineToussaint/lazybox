import { useEffect } from 'react';
import type { Extension } from '@lazybox/protocol';
import { LessonsInbox, type useLessonInbox } from './LessonsInbox';
import { SettingsHeader } from './settings-parts';
import './lessons-inbox.css';

/**
 * Settings → Learning: what agents learn from the person's work. Lessons
 * (subtitle Compound Engineering) with its inbox, and the person's profile
 * extension (Know Me; its id stays clone-me), linked to its own page.
 */
export function LearningSettings({ lessonsOn, extensions, lessons, onOpenExtension }: {
  lessonsOn: boolean;
  extensions: Extension[];
  lessons: ReturnType<typeof useLessonInbox>;
  onOpenExtension(id: string): void;
}) {
  const { reload } = lessons;
  // Shown: read the inbox again, so a review that finished meanwhile is listed.
  useEffect(() => { if (lessonsOn) reload(); }, [lessonsOn, reload]);
  const lessonsName = extensions.find(extension => extension.id === 'compound-engineering')?.name || 'Lessons';
  const profileName = extensions.find(extension => extension.id === 'clone-me')?.name || 'Know Me';
  return <div className="learning-settings">
    <SettingsHeader title="Learning" description="What agents learn from your work: lessons for your repositories’ instructions, and what they know about you."/>
    <section className="learning-section" aria-labelledby="learning-lessons">
      <h3 id="learning-lessons">{lessonsName} <small>Compound Engineering</small></h3>
      <p>When you close or archive work, it can be reviewed for lessons. Each proposed lesson waits here with its evidence: accept a repository lesson to open a pull request that edits its AGENTS.md, or add a lesson about you to your profile.</p>
      {lessonsOn ? <LessonsInbox {...lessons}/> : <>
        <p>Turn on {lessonsName} to review closed work for lessons.</p>
        <button type="button" onClick={() => onOpenExtension('compound-engineering')}>Open {lessonsName} page</button>
      </>}
    </section>
    <section className="learning-section" aria-labelledby="learning-profile">
      <h3 id="learning-profile">{profileName}</h3>
      <p>Your working preferences, which every agent’s briefing includes, and the routine answers it can give for you.</p>
      <button type="button" onClick={() => onOpenExtension('clone-me')}>Open {profileName} page</button>
    </section>
  </div>;
}
