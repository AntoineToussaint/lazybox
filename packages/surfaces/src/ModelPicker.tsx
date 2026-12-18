import { useId, useLayoutEffect, useRef, useState } from 'react';
import { modelName } from './conversation-model';
import './model-picker.css';

type Model = {value: string; displayName: string; description?: string};
const key = (s: string) => s.trim().toLowerCase();

export function ModelPicker({value, onChange, models, disabled}: {
  value: string; onChange(value: string): void; models: readonly Model[]; disabled?: boolean;
}) {
  const id = useId(), input = useRef<HTMLInputElement>(null), menu = useRef<HTMLDivElement>(null);
  const [query, setQuery] = useState<string | null>(null);
  const [index, setIndex] = useState(-1);
  const seen = new Set<string>();
  const rows = [{value:'', displayName:'Provider default'}, ...models].filter(m => {
    const k = key(m.value);
    if (seen.has(k)) return false;
    seen.add(k);
    return key(m.value + ' ' + m.displayName + ' ' + modelName(m.value)).includes(key(query || ''));
  });
  const open = !disabled && query !== null && rows.length > 0;
  const show = (s:string|null) => {setQuery(s); setIndex(-1);};
  const choose = (m:Model) => {onChange(m.value); show(null);};
  // A top-layer list avoids clipping inside scrollable dialogs and drawers.
  useLayoutEffect(() => {
    const box = input.current, popup = menu.current;
    if (!open || !box || !popup) return;
    popup.showPopover();
    const place = () => {
      const r = box.getBoundingClientRect();
      const above = innerHeight - r.bottom < 210 && r.top > innerHeight - r.bottom;
      const width = Math.min(Math.max(264,r.width),innerWidth-24);
      Object.assign(popup.style, {width: width+'px', left: Math.max(12,Math.min(r.left,innerWidth-width-12))+'px',
        maxHeight: Math.min(300,(above ? r.top : innerHeight-r.bottom)-16)+'px',
        top: above ? 'auto' : r.bottom+5+'px', bottom: above ? innerHeight-r.top+5+'px' : 'auto'});
    };
    place();
    window.addEventListener('resize',place);
    document.addEventListener('scroll',place,true);
    return () => {
      window.removeEventListener('resize',place);
      document.removeEventListener('scroll',place,true);
      if (popup.matches(':popover-open')) popup.hidePopover();
    };
  },[open]);
  useLayoutEffect(() => {
    if (open) menu.current?.querySelector('[data-active=true]')?.scrollIntoView({block:'nearest'});
  },[open,index]);
  return <div className="model-picker">
    <label htmlFor={id}>Model</label>
    <input id={id} ref={input} role="combobox" aria-label="Model" aria-expanded={open} aria-autocomplete="list"
      aria-controls={open ? id+'-models' : undefined} aria-activedescendant={open && rows[index] ? id+'-'+index : undefined}
      placeholder="Provider default" autoComplete="off" spellCheck={false} value={value} disabled={disabled}
      onFocus={e => {show(''); e.target.select();}} onClick={() => {if (!open) show('');}} onBlur={() => show(null)}
      onChange={e => {show(e.target.value); onChange(e.target.value);}}
      onKeyDown={e => {
        if (e.nativeEvent.isComposing) return;
        if (e.key === 'Escape' && query !== null) show(null);
        else if (e.key === 'Enter' && open && rows[index]) choose(rows[index]);
        else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
          if (!open) show('');
          else setIndex(e.key === 'ArrowDown' ? (index+1)%rows.length : index <= 0 ? rows.length-1 : index-1);
        } else return;
        e.preventDefault(); e.stopPropagation();
      }}/>
    {open && <div ref={menu} popover="manual" className="model-options" role="listbox" aria-label="Models" id={id+'-models'}>
      {rows.map((m,i) => {
        const name = m.value ? modelName(m.value,models) : m.displayName;
        const selected = key(value) === key(m.value);
        const ambiguous = m.value && models.some(other => other.value !== m.value && modelName(other.value,models) === name);
        return <div role="option" key={m.value} id={id+'-'+i} data-active={index===i} aria-selected={selected}
          title={m.description || m.value} onMouseDown={e=>e.preventDefault()} onClick={()=>choose(m)}>
          <span>{name}{ambiguous && <small>{m.value}</small>}</span>
          {selected && <span aria-hidden="true">✓</span>}
        </div>;
      })}
    </div>}
  </div>;
}
