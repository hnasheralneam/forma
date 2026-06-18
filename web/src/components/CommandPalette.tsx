import { useState, useEffect, useRef } from 'react';
import { Terminal, Cpu, Settings, Plus, Search } from 'lucide-react';

interface Tool {
  dir: string;
  manifest: {
    name: string;
    description: string;
    input_schema: unknown;
    execution_command: string;
  };
}

interface PaletteItem {
  id: string;
  label: string;
  sublabel?: string;
  icon: React.ReactNode;
  action: () => void;
  category: string;
}

interface Props {
  tools: Tool[];
  onClose: () => void;
  onLoadTool: (name: string) => void;
  onNewSession: () => void;
  onOpenSettings: () => void;
  onSendPrompt: (prompt: string) => void;
}

export default function CommandPalette({ tools, onClose, onLoadTool, onNewSession, onOpenSettings, onSendPrompt }: Props) {
  const [query, setQuery] = useState('');
  const [selected, setSelected] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    inputRef.current?.focus();
  }, []);

  const allItems: PaletteItem[] = [
    {
      id: 'new-session',
      label: 'New Session',
      sublabel: 'Start a fresh conversation',
      icon: <Plus size={12} />,
      action: () => { onNewSession(); onClose(); },
      category: 'Actions',
    },
    {
      id: 'open-settings',
      label: 'Open Settings',
      sublabel: 'Configure API key and model',
      icon: <Settings size={12} />,
      action: () => { onOpenSettings(); onClose(); },
      category: 'Actions',
    },
    ...tools.map(t => ({
      id: `tool-${t.manifest.name}`,
      label: t.manifest.name,
      sublabel: t.manifest.description,
      icon: <Cpu size={12} />,
      action: () => { onLoadTool(t.manifest.name); onClose(); },
      category: 'Tools',
    })),
  ];

  const filtered = query.trim()
    ? allItems.filter(item =>
        item.label.toLowerCase().includes(query.toLowerCase()) ||
        (item.sublabel || '').toLowerCase().includes(query.toLowerCase()) ||
        item.category.toLowerCase().includes(query.toLowerCase())
      )
    : allItems;

  const handleKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      setSelected(s => Math.min(s + 1, filtered.length - 1));
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      setSelected(s => Math.max(s - 1, 0));
    } else if (e.key === 'Enter') {
      e.preventDefault();
      if (filtered[selected]) {
        filtered[selected].action();
      } else if (query.trim()) {
        onSendPrompt(query.trim());
        onClose();
      }
    } else if (e.key === 'Escape') {
      onClose();
    }
  };

  const categories = [...new Set(filtered.map(i => i.category))];

  return (
    <div className="fixed inset-0 z-50 flex items-start justify-center pt-[15vh] palette-backdrop" onClick={onClose}>
      <div
        className="w-[580px] glass-panel border-blueprint/40 shadow-[0_0_60px_rgba(96,165,250,0.2)] animate-scale-in overflow-hidden"
        onClick={e => e.stopPropagation()}
      >
        {/* Search input */}
        <div className="flex items-center gap-3 px-4 py-3 border-b border-blueprint/15">
          <Search size={14} className="text-blueprint/60 flex-shrink-0" />
          <input
            ref={inputRef}
            type="text"
            value={query}
            onChange={e => { setQuery(e.target.value); setSelected(0); }}
            onKeyDown={handleKeyDown}
            placeholder="Search tools, actions, sessions..."
            className="flex-1 bg-transparent text-sm text-ink placeholder-blueprint/30 focus:outline-none font-mono"
          />
          <kbd className="text-[9px] text-blueprint/30 border border-blueprint/15 px-1.5 py-0.5 font-sans">ESC</kbd>
        </div>

        {/* Results */}
        <div className="max-h-96 overflow-y-auto">
          {filtered.length === 0 && query.trim() ? (
            <button
              onClick={() => { onSendPrompt(query.trim()); onClose(); }}
              className="w-full flex items-center gap-3 px-4 py-3 hover:bg-blueprint/10 transition-all text-left"
            >
              <Terminal size={12} className="text-blueprint/60 flex-shrink-0" />
              <div>
                <div className="text-xs text-blueprint">Ask Forma: <span className="text-ink">"{query}"</span></div>
                <div className="text-[10px] text-blueprint/40 uppercase">Send as prompt</div>
              </div>
            </button>
          ) : null}

          {categories.map(cat => {
            const items = filtered.filter(i => i.category === cat);
            return (
              <div key={cat}>
                <div className="px-4 py-1.5 text-[9px] text-blueprint/40 uppercase tracking-widest font-bold font-sans border-b border-blueprint/5 bg-void-deep/40">
                  {cat}
                </div>
                {items.map((item) => {
                  const globalIdx = filtered.indexOf(item);
                  return (
                    <button
                      key={item.id}
                      onClick={item.action}
                      onMouseEnter={() => setSelected(globalIdx)}
                      className={`w-full flex items-center gap-3 px-4 py-2.5 transition-all text-left ${
                        selected === globalIdx ? 'bg-blueprint/10 border-l-2 border-l-blueprint' : 'hover:bg-blueprint/5'
                      }`}
                    >
                      <span className="text-blueprint/60 flex-shrink-0">{item.icon}</span>
                      <div className="min-w-0">
                        <div className="text-xs text-ink font-mono truncate">{item.label}</div>
                        {item.sublabel && (
                          <div className="text-[10px] text-blueprint/50 truncate uppercase">{item.sublabel}</div>
                        )}
                      </div>
                    </button>
                  );
                })}
              </div>
            );
          })}

          {filtered.length === 0 && !query.trim() && (
            <div className="p-6 text-center text-blueprint/30 text-xs uppercase tracking-widest">
              No items available
            </div>
          )}
        </div>

        <div className="border-t border-blueprint/10 px-4 py-2 flex items-center gap-4 text-[9px] text-blueprint/30 font-sans">
          <span>↑↓ navigate</span>
          <span>↵ select</span>
          <span>esc close</span>
        </div>
      </div>
    </div>
  );
}
