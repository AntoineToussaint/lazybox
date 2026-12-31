import { useRef, type KeyboardEvent } from "react";
import type { RepositoryBranches } from "@lazybox/protocol";
import { RepositoryBrowser } from "./RepositoryBrowser";
import { useRepositoryCatalog } from "./repository-catalog";
import { useRunner } from "./RunnerContext";
import { StartFromChip, StartFromPicker } from "./StartFrom";

/**
 * New workspace's repository chooser, shared with New mission: search the
 * catalog, the chosen repositories listed apart, and on each "from main ▾"
 * (⌥B) the branch of origin its work starts from. The caller owns the
 * choice: the repositories, each one's start, and which picker is open.
 */
export function RepositoryStartChooser({
  splitSelection = true,
  selected,
  onSelected,
  onActivate,
  starts,
  onStart,
  startInfo,
  onStartInfo,
  startPicker,
  onStartPicker,
  included,
  disabled = false,
  initialQuery,
  autoFocus,
  chooseRepositoryFolder,
}: {
  /** Chosen repositories above the results (creating); false lists them as chips (adding to a workspace). */
  splitSelection?: boolean;
  selected: ReadonlySet<string>;
  onSelected(value: Set<string>): void;
  /** Double-click: choose this repository and finish at once. */
  onActivate?(identity: string): void;
  /** The branch each repository starts from, by identity; missing or empty is origin's default. */
  starts: Readonly<Record<string, string>>;
  onStart(identity: string, branch: string): void;
  /** What the Runner knows of each repository's branches (`useRepositoryStarts`). */
  startInfo: Readonly<Record<string, RepositoryBranches | undefined>>;
  onStartInfo(identity: string, info: RepositoryBranches): void;
  /** The repository whose branch picker is open. */
  startPicker?: string;
  onStartPicker(identity: string | undefined): void;
  included?: ReadonlySet<string>;
  disabled?: boolean;
  initialQuery?: string;
  /** Focus the search when shown (a dialog's first field); a form's later field says false. */
  autoFocus?: boolean;
  chooseRepositoryFolder?(): Promise<string | null>;
}) {
  const { api } = useRunner();
  const { catalog } = useRepositoryCatalog(api);
  const root = useRef<HTMLDivElement>(null);
  const repositoryName = (identity: string) =>
    catalog?.entries.find((r) => r.identity === identity)?.name || identity.replace(/^github:/, "");
  const closeStart = (identity: string) => {
    onStartPicker(undefined);
    requestAnimationFrame(() => root.current?.querySelector<HTMLElement>(`[data-start-from="${CSS.escape(identity)}"]`)?.focus());
  };
  return (
    <div className="repository-start-chooser" ref={root}>
      <RepositoryBrowser
        splitSelection={splitSelection}
        autoFocus={autoFocus}
        renderBranch={(identity) => (<>
          <StartFromChip
            identity={identity}
            repository={repositoryName(identity)}
            branch={starts[identity] ?? ""}
            info={startInfo[identity]}
            disabled={disabled}
            expanded={startPicker === identity}
            onOpen={() => (startPicker === identity ? closeStart(identity) : onStartPicker(identity))}
          />
          {startPicker === identity && !disabled && (
            <StartFromPicker
              api={api}
              identity={identity}
              repository={repositoryName(identity)}
              info={startInfo[identity]}
              current={starts[identity] ?? ""}
              onInfo={(info) => onStartInfo(identity, info)}
              onClose={() => closeStart(identity)}
              onPick={(picked) => {
                onStart(identity, picked);
                closeStart(identity);
              }}
            />
          )}
        </>)}
        selected={selected}
        included={included}
        disabled={disabled}
        initialQuery={initialQuery}
        onSelected={onSelected}
        onActivate={onActivate}
        chooseRepositoryFolder={chooseRepositoryFolder}
      />
    </div>
  );
}

/**
 * ⌥B anywhere in a sheet holding the chooser: open the branch picker of the
 * focused chosen repository, else of the first. True when it took the key.
 */
export function startFromKey(event: KeyboardEvent, chosen: readonly string[], open: (identity: string) => void): boolean {
  // A key in a dialog opened over the sheet (Connections & folders) is that dialog's.
  if (event.target instanceof Element && event.target.closest("dialog") !== event.currentTarget.closest("dialog")) return false;
  if (!event.altKey || event.metaKey || event.ctrlKey || event.code !== "KeyB" || !chosen.length) return false;
  event.preventDefault();
  event.stopPropagation();
  const focused = (document.activeElement as HTMLElement | null)?.closest<HTMLElement>("[data-start-from]")?.dataset.startFrom;
  open(focused && chosen.includes(focused) ? focused : chosen[0]);
  return true;
}
