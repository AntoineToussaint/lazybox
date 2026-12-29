import { useContext, useRef, useState, type ReactNode } from 'react';
import { ArtifactExportContext } from './artifact-export';
import { Icon } from './Icons';
import './figure-table.css';

// Preserve numbers, but prevent spreadsheet apps from evaluating untrusted cells.
function spreadsheetCell(text: string) {
  return /^\s*[=+@-]/.test(text) && !/^[+-]?\d+(\.\d+)?$/.test(text) ? "'" + text : text;
}

export function FigureTable({ children }: { children?: ReactNode }) {
  const table = useRef<HTMLTableElement>(null);
  const dialog = useRef<HTMLDialogElement>(null);
  const save = useContext(ArtifactExportContext);
  const [message, setMessage] = useState('');
  const [expanded, setExpanded] = useState(false);
  async function transfer(csv: boolean) {
    if (!table.current) return;
    const text = Array.from(table.current.rows, row => Array.from(row.cells, cell => {
      const value = spreadsheetCell(cell.innerText.trim());
      return csv ? '"' + value.replaceAll('"', '""') + '"' : value.replace(/[\r\n\t]+/g, ' ');
    }).join(csv ? ',' : '\t')).join('\r\n');
    try {
      if (!csv) await navigator.clipboard.writeText(text);
      else if (save) {
        if (!await save('table.csv', text)) return;
      } else {
        const link = document.createElement('a');
        link.href = URL.createObjectURL(new Blob([text], { type: 'text/csv;charset=utf-8' }));
        link.download = 'table.csv';
        link.click();
        setTimeout(() => URL.revokeObjectURL(link.href), 30000);
      }
      setMessage(csv ? 'CSV exported' : 'Copied');
    } catch { setMessage(csv ? 'Export failed' : 'Copy failed'); }
  }
  const tools = <div role="toolbar" aria-label="Table actions" className="figure-tools">
    <span role="status">{message}</span>
    <button type="button" onClick={() => void transfer(false)}>Copy table</button>
    <button type="button" onClick={() => void transfer(true)}>Export CSV</button>
    <button type="button" aria-label={expanded ? 'Close full screen' : 'Expand table'} onClick={() => {
      if (expanded) dialog.current?.close();
      else { setMessage(''); setExpanded(true); dialog.current?.showModal(); }
    }}><Icon name={expanded ? 'close' : 'expand'} size={15}/></button>
  </div>;
  return <div className="figure-table">
    {tools}
    <div className="doc-table" role="region" aria-label="Table" tabIndex={0}><table ref={table}>{children}</table></div>
    <dialog ref={dialog} className="diagram-fullscreen table-fullscreen" aria-label="Table, full screen" onClose={() => { setExpanded(false); setMessage(''); }}>
      {expanded && <>{tools}<div className="doc-table" tabIndex={0}><table>{children}</table></div></>}
    </dialog>
  </div>;
}
