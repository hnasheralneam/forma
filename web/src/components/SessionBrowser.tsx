import { useEffect, useState } from 'react';
import { Plus, Trash2, GitBranch, X, MessageSquare } from 'lucide-react';

const API_BASE = 'http://localhost:4141';

interface SessionInfo {
  id: string;
  message_count: number;
  last_updated: string;
  preview: string;
}

interface Props {
  currentSessionId: string;
  onSelect: (id: string) => void;
  onClose: () => void;
}

export default function SessionBrowser({ currentSessionId, onSelect, onClose }: Props) {
  const [sessions, setSessions] = useState<SessionInfo[]>([]);
  const [loading, setLoading] = useState(true);

  const load = () => {
    fetch(`${API_BASE}/api/sessions`)
      .then(r => r.json())
      .then((data: SessionInfo[]) => {
        setSessions(data || []);
        setLoading(false);
      })
      .catch(() => setLoading(false));
  };

  useEffect(() => { load(); }, []);

  const newSession = () => {
    const id = `session_${Date.now()}`;
    onSelect(id);
    onClose();
  };

  const deleteSession = async (id: string, e: React.MouseEvent) => {
    e.stopPropagation();
    if (!confirm(`Delete session "${id}"?`)) return;
    await fetch(`${API_BASE}/api/sessions/${encodeURIComponent(id)}`, { method: 'DELETE' });
    if (id === currentSessionId) onSelect('session_default');
    load();
  };

  return (
    <div className="absolute left-0 top-0 h-full w-72 z-40 glass-panel border-r border-blueprint/20 flex flex-col animate-slide-in-left shadow-[4px_0_30px_rgba(0,0,0,0.5)]">
      {/* Header */}
      <div className="h-14 border-b border-blueprint/15 flex items-center justify-between px-4 bg-void-light/60 backdrop-blur flex-shrink-0">
        <div className="flex items-center gap-2 text-blueprint">
          <MessageSquare size={13} />
          <span className="font-sans font-black text-xs uppercase tracking-widest text-glow">Sessions</span>
        </div>
        <div className="flex items-center gap-1.5">
          <button
            onClick={newSession}
            className="p-1.5 border border-blueprint/20 text-blueprint hover:border-blueprint hover:bg-blueprint/10 transition-all"
            title="New session"
          >
            <Plus size={12} />
          </button>
          <button
            onClick={onClose}
            className="p-1.5 border border-blueprint/20 text-blueprint/50 hover:text-blueprint hover:border-blueprint/50 transition-all"
          >
            <X size={12} />
          </button>
        </div>
      </div>

      {/* Session List */}
      <div className="flex-1 overflow-y-auto">
        {loading ? (
          <div className="p-4 text-blueprint/40 text-[10px] uppercase tracking-widest">Loading...</div>
        ) : sessions.length === 0 ? (
          <div className="p-4 text-blueprint/30 text-[10px] uppercase tracking-widest text-center">
            No saved sessions.<br />
            <span className="text-blueprint/50">Start a conversation to create one.</span>
          </div>
        ) : (
          sessions.map(s => (
            <button
              key={s.id}
              onClick={() => { onSelect(s.id); onClose(); }}
              className={`w-full text-left p-3 border-b border-blueprint/5 hover:bg-blueprint/5 transition-all group relative ${
                s.id === currentSessionId ? 'bg-blueprint/10 border-l-2 border-l-blueprint' : ''
              }`}
            >
              <div className="flex items-start justify-between gap-2">
                <div className="flex-1 min-w-0">
                  <div className={`text-[10px] font-bold uppercase tracking-wider truncate ${
                    s.id === currentSessionId ? 'text-blueprint' : 'text-ink/70'
                  }`}>
                    {s.id === 'session_default' ? 'DEFAULT' : s.id.replace(/^session_/, '')}
                  </div>
                  {s.preview && (
                    <div className="text-[10px] text-blueprint/50 mt-0.5 truncate leading-relaxed">
                      {s.preview}
                    </div>
                  )}
                  <div className="text-[9px] text-blueprint/30 mt-1 flex items-center gap-2">
                    <span>{s.message_count} msgs</span>
                    {s.last_updated && (
                      <span>{new Date(s.last_updated).toLocaleDateString()}</span>
                    )}
                  </div>
                </div>
                <div className="flex items-center gap-1 opacity-0 group-hover:opacity-100 transition-opacity flex-shrink-0">
                  <button
                    onClick={e => deleteSession(s.id, e)}
                    className="p-1 text-red-400/60 hover:text-red-400 transition-colors"
                    title="Delete session"
                  >
                    <Trash2 size={9} />
                  </button>
                </div>
              </div>
              {s.id === currentSessionId && (
                <div className="absolute right-2 top-1/2 -translate-y-1/2">
                  <GitBranch size={9} className="text-blueprint/40" />
                </div>
              )}
            </button>
          ))
        )}
      </div>
    </div>
  );
}
