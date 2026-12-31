import { createContext } from 'react';
import type { WorkspaceHost } from '@lazybox/platform';

/** What the window's host adds to finding repositories: a sign-in browser, the clipboard, a folder picker. */
export const RepositoryHostContext = createContext<Pick<WorkspaceHost, 'openSignIn' | 'copySignInCode' | 'chooseRepositoryFolder' | 'chooseRepositoryFolders'>>({});
