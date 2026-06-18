import React, { useState, useEffect, useRef, useCallback } from 'react';
import {
  Terminal,
  Cpu,
  RefreshCw,
  Send,
  Sliders,
  Layers,
  ExternalLink,
  Code2,
  MessageSquare,
  Upload,
  X,
  MoreVertical,
  Trash2,
  Play,
  ChevronDown,
  ChevronRight,
  WifiOff,
  Wifi,
  Square,
  Sparkles,
  Sun,
  Moon,
} from 'lucide-react';

import ChatMessage from './components/ChatMessage';
import CommandPalette from './components/CommandPalette';
import SourceViewer from './components/SourceViewer';
import SessionBrowser from './components/SessionBrowser';

// ─── Constants ────────────────────────────────────────────────────────────────

const API_BASE = 'http://localhost:4141';

const STARTER_TEMPLATES = [
  { label: 'JSON Formatter', icon: '{ }', prompt: 'Build a JSON formatter/validator tool with a large input textarea. Support pretty-print with 2 or 4 space indentation, minify, and a copy-to-clipboard button. Show syntax errors inline.' },
  { label: 'Base64 Encoder', icon: '64',  prompt: 'Build a Base64 encoder/decoder tool with two text areas. Include encode and decode buttons, and auto-detect which mode to use based on the input content.' },
  { label: 'Regex Tester',   icon: '/./', prompt: 'Build a regex tester tool where users enter a pattern and flags, then a test string. Highlight all matches inline and show match groups in a results table.' },
  { label: 'Hash Calculator',icon: '#',   prompt: 'Build a hash calculator tool that takes text or file content and computes MD5, SHA1, SHA256, and SHA512 hashes. Show all four side-by-side with copy buttons.' },
  { label: 'UUID Generator', icon: '⊕',  prompt: 'Build a UUID v4 generator that generates between 1 and 100 UUIDs at once (configurable). Show them in a scrollable list with a one-click "copy all" button.' },
  { label: 'Timestamp Tool', icon: '⏱',  prompt: 'Build a Unix timestamp converter. Let users input a timestamp or date string, and show it in multiple formats: Unix ms, ISO 8601, local time, and relative time. Also show the current timestamp live.' },
  { label: 'Color Converter',icon: '●',  prompt: 'Build a color utility tool that converts between HEX, RGB, HSL, and CSS formats. Show a live color swatch. Let the user pick a color or type a value in any format.' },
  { label: 'Diff Viewer',    icon: '±',  prompt: 'Build a text diff viewer with two input textareas (left=original, right=modified). Show a line-by-line diff with added lines in green and removed lines in red, like a git diff.' },
];

const EXT_LANGUAGE_BADGE: Record<string, { label: string; color: string }> = {
  py: { label: 'Python', color: 'text-yellow-400 border-yellow-400/30' },
  go: { label: 'Go',     color: 'text-cyan-400  border-cyan-400/30'   },
  sh: { label: 'Shell',  color: 'text-green-400 border-green-400/30'  },
  js: { label: 'JS',     color: 'text-yellow-300 border-yellow-300/30'},
  ts: { label: 'TS',     color: 'text-blue-400  border-blue-400/30'   },
  rb: { label: 'Ruby',   color: 'text-red-400   border-red-400/30'    },
  rs: { label: 'Rust',   color: 'text-orange-400 border-orange-400/30'},
};

function detectLangBadge(cmd: string): { label: string; color: string } | null {
  const c = cmd.toLowerCase();
  if (c.startsWith('python'))                       return EXT_LANGUAGE_BADGE.py;
  if (c.startsWith('go run') || c.endsWith('.go')) return EXT_LANGUAGE_BADGE.go;
  if (c.startsWith('node')   || c.endsWith('.js')) return EXT_LANGUAGE_BADGE.js;
  if (c.startsWith('bash')   || c.startsWith('sh ') || c.endsWith('.sh')) return EXT_LANGUAGE_BADGE.sh;
  if (c.startsWith('ruby')   || c.endsWith('.rb'))  return EXT_LANGUAGE_BADGE.rb;
  if (c.endsWith('.ts'))                             return EXT_LANGUAGE_BADGE.ts;
  if (c.endsWith('.rs'))                             return EXT_LANGUAGE_BADGE.rs;
  return null;
}

const WELCOME: Message = {
  role: 'assistant',
  content: 'SYSTEM INITIALIZED // WELCOME TO FORMA.\nI am your JIT engineering assistant. I can synthesize software tools on-the-fly and execute standard terminal tools. What would you like to build or run?',
};

// ─── Types ────────────────────────────────────────────────────────────────────

interface Tool {
  dir: string;
  manifest: {
    name: string;
    description: string;
    input_schema: unknown;
    execution_command: string;
  };
}

interface Message {
  role: 'user' | 'assistant' | 'tool';
  content: string;
}

interface ExecutionLogEntry {
  timestamp: string;
  tool_name: string;
  mode: string;
  stdout: string;
  stderr: string;
  exit_code: number;
  duration_ms: number;
  timed_out: boolean;
  success: boolean;
  error?: string;
}

interface ActiveToolExecution {
  callId: string;
  name: string;
  inputs: unknown;
  output?: string;
  status: 'running' | 'completed' | 'failed';
  collapsed?: boolean;
}

// ─── App ──────────────────────────────────────────────────────────────────────

export default function App() {
  // ── State ──────────────────────────────────────────────────────────────────
  const [sessionId,          setSessionId         ] = useState<string>('session_default');
  const [prompt,             setPrompt            ] = useState<string>('');
  const [history,            setHistory           ] = useState<Message[]>([WELCOME]);
  const [tools,              setTools             ] = useState<Tool[]>([]);
  const [loading,            setLoading           ] = useState<boolean>(false);
  const [buildingToolName,   setBuildingToolName  ] = useState<string | null>(null);
  const [buildingPhase,      setBuildingPhase     ] = useState<'building' | 'testing'>('building');
  const [executions,         setExecutions        ] = useState<Record<string, ActiveToolExecution>>({});
  const [activeHtml,         setActiveHtml        ] = useState<string>('');
  const [activeJs,           setActiveJs          ] = useState<string>('');
  const [activeToolName,     setActiveToolName    ] = useState<string>('');
  const [toolLogs,           setToolLogs          ] = useState<ExecutionLogEntry[]>([]);
  const [showLogs,           setShowLogs          ] = useState<boolean>(false);
  const [logsLoading,        setLogsLoading       ] = useState<boolean>(false);
  const [searchQuery,        setSearchQuery       ] = useState<string>('');
  const [loadingToolName,    setLoadingToolName   ] = useState<string | null>(null);
  const [toolMenuOpen,       setToolMenuOpen      ] = useState<string | null>(null);
  const [apiKey,             setApiKey            ] = useState<string>('');
  const [apiBase,            setApiBase           ] = useState<string>('');
  const [modelName,          setModelName         ] = useState<string>('');
  const [soul,               setSoul              ] = useState<string>('');
  const [showSetup,          setShowSetup         ] = useState<boolean>(false);
  const [showSessionBrowser, setShowSessionBrowser] = useState<boolean>(false);
  const [showSourceViewer,   setShowSourceViewer  ] = useState<string | null>(null);
  const [showCommandPalette, setShowCommandPalette] = useState<boolean>(false);
  const [showTemplateGallery,setShowTemplateGallery]= useState<boolean>(false);
  const [showImportModal,    setShowImportModal   ] = useState<boolean>(false);
  const [daemonOnline,       setDaemonOnline      ] = useState<boolean | null>(null);
  const [showOnlineToast,    setShowOnlineToast   ] = useState<boolean>(false);
  const [splitPercent,       setSplitPercent      ] = useState<number>(45);
  const [theme,              setTheme             ] = useState<'dark' | 'light'>(() => {
    const s = localStorage.getItem('forma-theme');
    if (s === 'dark' || s === 'light') return s;
    return window.matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark';
  });

  // ── Refs ───────────────────────────────────────────────────────────────────
  const abortControllerRef = useRef<AbortController | null>(null);
  const isDraggingRef      = useRef<boolean>(false);
  const containerRef       = useRef<HTMLDivElement>(null);
  const chatEndRef         = useRef<HTMLDivElement>(null);
  const textareaRef        = useRef<HTMLTextAreaElement>(null);
  const importFileRef      = useRef<HTMLInputElement>(null);
  const prevOnlineRef      = useRef<boolean | null>(null);

  // ── API helpers (declared before effects that call them) ──────────────────

  const fetchTools = useCallback(async () => {
    try {
      const res = await fetch(`${API_BASE}/api/tools`);
      if (res.ok) setTools(await res.json());
    } catch { /* daemon offline */ }
  }, []);

  const fetchConfigAndSoul = useCallback(async () => {
    try {
      const resConfig = await fetch(`${API_BASE}/api/config`);
      if (resConfig.ok) {
        const cfg = await resConfig.json();
        setApiKey(cfg.api_key || '');
        setApiBase(cfg.api_base || '');
        setModelName(cfg.model || '');
        if (!cfg.api_key) setShowSetup(true);
      }
      const resSoul = await fetch(`${API_BASE}/api/soul`);
      if (resSoul.ok) {
        const sd = await resSoul.json();
        setSoul(sd.content || '');
      }
    } catch { /* offline */ }
  }, []);

  const loadToolCanvas = useCallback(async (toolName: string) => {
    setLoadingToolName(toolName);
    setShowLogs(false);
    setToolLogs([]);
    try {
      const res = await fetch(`${API_BASE}/api/tools/ui/${encodeURIComponent(toolName)}`);
      if (res.ok) {
        const data = await res.json();
        setActiveToolName(toolName);
        setActiveHtml(data.ui_html || '');
        setActiveJs(data.ui_js || '');
      } else {
        setActiveToolName(toolName);
        setActiveHtml(`<div class="p-6 text-center"><h2 class="text-cyan-400 text-xl uppercase tracking-wider mb-2">${toolName}</h2><p class="text-slate-400">Tool loaded. Ask the assistant to execute it, or update its interface.</p></div>`);
        setActiveJs('');
      }
    } catch {
      setActiveToolName(toolName);
      setActiveHtml(`<div class="p-6 text-center"><h2 class="text-cyan-400 text-xl uppercase tracking-wider mb-2">${toolName}</h2><p class="text-slate-400">Tool loaded.</p></div>`);
      setActiveJs('');
    } finally {
      setLoadingToolName(null);
    }
  }, []);

  const fetchToolLogs = useCallback(async (toolName: string) => {
    setLogsLoading(true);
    try {
      const res = await fetch(`${API_BASE}/api/tools/logs/${encodeURIComponent(toolName)}?limit=10`);
      if (res.ok) {
        const data = await res.json();
        setToolLogs(data.logs || []);
      }
    } finally {
      setLogsLoading(false);
    }
  }, []);

  const deleteTool = useCallback(async (toolName: string) => {
    if (!confirm(`Delete tool "${toolName}"?`)) return;
    await fetch(`${API_BASE}/api/tools/delete`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ tool_name: toolName }),
    });
    setActiveToolName(prev => {
      if (prev === toolName) { setActiveHtml(''); setActiveJs(''); return ''; }
      return prev;
    });
    fetchTools();
  }, [fetchTools]);

  // ── Effects ────────────────────────────────────────────────────────────────

  useEffect(() => {
    // eslint-disable-next-line react-hooks/set-state-in-effect
    fetchTools();
    fetchConfigAndSoul();
  }, [fetchTools, fetchConfigAndSoul]);

  useEffect(() => {
    // eslint-disable-next-line react-hooks/set-state-in-effect
    fetchTools();
  }, [sessionId, fetchTools]);

  // Daemon health check — uses a ref to track previous state, avoids stale closure
  useEffect(() => {
    const check = async () => {
      try {
        const r = await fetch(`${API_BASE}/api/tools`, { signal: AbortSignal.timeout(3000) });
        const isNow = r.ok;
        setDaemonOnline(isNow);
        if (isNow && prevOnlineRef.current === false) {
          setShowOnlineToast(true);
          setTimeout(() => setShowOnlineToast(false), 3000);
        }
        prevOnlineRef.current = isNow;
      } catch {
        setDaemonOnline(false);
        prevOnlineRef.current = false;
      }
    };
    check();
    const id = setInterval(check, 15000);
    return () => clearInterval(id);
  }, []);

  // Keyboard shortcuts
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key === 'k') {
        e.preventDefault();
        setShowCommandPalette(p => !p);
      }
      if (e.key === 'Escape') {
        setShowCommandPalette(false);
        setShowTemplateGallery(false);
        setShowSourceViewer(null);
        setShowImportModal(false);
        setToolMenuOpen(null);
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  // Resizable pane drag — manipulate body cursor instead of reading ref in render
  useEffect(() => {
    const onMove = (e: MouseEvent) => {
      if (!isDraggingRef.current || !containerRef.current) return;
      const rect = containerRef.current.getBoundingClientRect();
      const pct  = ((e.clientX - rect.left) / rect.width) * 100;
      setSplitPercent(Math.max(25, Math.min(75, pct)));
    };
    const onUp = () => {
      isDraggingRef.current = false;
      document.body.style.cursor     = '';
      document.body.style.userSelect = '';
    };
    window.addEventListener('mousemove', onMove);
    window.addEventListener('mouseup',   onUp);
    return () => {
      window.removeEventListener('mousemove', onMove);
      window.removeEventListener('mouseup',   onUp);
    };
  }, []);

  // iframe executeTool bridge
  useEffect(() => {
    const handleMessage = async (event: MessageEvent) => {
      if (event.data?.type !== 'executeTool') return;
      const { toolName, inputs, requestId } = event.data;
      try {
        const res = await fetch(`${API_BASE}/api/tools/execute`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ tool_name: toolName, inputs }),
        });
        const target = event.source as Window;
        if (res.ok) {
          const data = await res.json();
          target.postMessage({ type: 'executeToolResponse', requestId, success: true, output: data.output }, '*');
        } else {
          target.postMessage({ type: 'executeToolResponse', requestId, success: false, error: await res.text() }, '*');
        }
      } catch (err: unknown) {
        (event.source as Window).postMessage({
          type: 'executeToolResponse', requestId, success: false,
          error: err instanceof Error ? err.message : 'unknown error',
        }, '*');
      }
    };
    window.addEventListener('message', handleMessage);
    return () => window.removeEventListener('message', handleMessage);
  }, []);

  useEffect(() => {
    chatEndRef.current?.scrollIntoView({ behavior: 'smooth' });
  }, [history, executions]);

  // Auto-resize textarea
  useEffect(() => {
    const ta = textareaRef.current;
    if (!ta) return;
    ta.style.height = 'auto';
    ta.style.height = `${Math.min(ta.scrollHeight, 120)}px`;
  }, [prompt]);

  // Sync theme to DOM + localStorage
  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    localStorage.setItem('forma-theme', theme);
  }, [theme]);

  // ── Event Handlers ─────────────────────────────────────────────────────────

  const handleSend = useCallback(async (overridePrompt?: string) => {
    const userPrompt = (overridePrompt ?? prompt).trim();
    if (!userPrompt || loading) return;

    setPrompt('');
    setLoading(true);
    setExecutions({});
    setHistory(prev => [...prev, { role: 'user', content: userPrompt }]);
    setHistory(prev => [...prev, { role: 'assistant', content: '' }]);

    const controller = new AbortController();
    abortControllerRef.current = controller;

    try {
      const response = await fetch(`${API_BASE}/api/chat`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ prompt: userPrompt, session_id: sessionId }),
        signal: controller.signal,
      });

      if (!response.body) throw new Error('No response body available for streaming.');

      const reader  = response.body.getReader();
      const decoder = new TextDecoder();
      let buffer    = '';

      while (true) {
        const { value, done } = await reader.read();
        if (done) break;

        buffer += decoder.decode(value, { stream: true });
        const lines = buffer.split('\n\n');
        buffer = lines.pop() || '';

        for (const line of lines) {
          if (!line.startsWith('data: ')) continue;
          try {
            const event = JSON.parse(line.slice(6));

            if (event.type === 'message') {
              setHistory(prev => {
                const copy = [...prev];
                const last = copy[copy.length - 1];
                if (!last || last.role !== 'assistant') copy.push({ role: 'assistant', content: event.content || '' });
                else last.content += event.content || '';
                return copy;
              });

            } else if (event.type === 'tool_start') {
              const payload = JSON.parse(event.content);
              if (payload.tool_name === 'forma_register_tool') {
                setBuildingPhase('building');
                setBuildingToolName(payload.inputs?.tool_name || 'app');
              } else if (payload.tool_name === 'forma_test_tool') {
                setBuildingPhase('testing');
                setBuildingToolName(prev => prev || payload.inputs?.tool_name || 'app');
              } else if (!payload.tool_name.startsWith('forma_')) {
                setExecutions(prev => ({
                  ...prev,
                  [payload.call_id]: { callId: payload.call_id, name: payload.tool_name, inputs: payload.inputs, status: 'running' },
                }));
              }

            } else if (event.type === 'tool_end') {
              const payload = JSON.parse(event.content);

              if (payload.tool_name === 'forma_test_tool')     { setBuildingToolName(null); setBuildingPhase('building'); }
              if (payload.tool_name === 'forma_register_tool') {
                setBuildingToolName(null);
                try {
                  const parsed = JSON.parse(payload.output);
                  if (parsed.status === 'success' && parsed.registered_tool) loadToolCanvas(parsed.registered_tool);
                } catch { /* ignore */ }
              }

              if (!payload.tool_name.startsWith('forma_')) {
                setExecutions(prev => ({
                  ...prev,
                  [payload.call_id]: { ...prev[payload.call_id], output: payload.output, status: 'completed' },
                }));
                // Auto-collapse after 4 seconds
                setTimeout(() => {
                  setExecutions(prev => {
                    if (!prev[payload.call_id]) return prev;
                    return { ...prev, [payload.call_id]: { ...prev[payload.call_id], collapsed: true } };
                  });
                }, 4000);
              }

              // Auto-load tool UI from output
              if (payload.output) {
                try {
                  const parsed = JSON.parse(payload.output);
                  if (parsed.ui_html || parsed.ui_js) {
                    setActiveHtml(parsed.ui_html || '');
                    setActiveJs(parsed.ui_js || '');
                    setActiveToolName(payload.tool_name);
                  }
                } catch {
                  if (payload.output.includes('<!DOCTYPE html>') || payload.output.includes('<html>')) {
                    setActiveHtml(payload.output); setActiveJs(''); setActiveToolName(payload.tool_name);
                  }
                }
              }

            } else if (event.type === 'done') {
              fetchTools();
            } else if (event.type === 'error') {
              setBuildingToolName(null);
              setHistory(prev => [...prev, { role: 'assistant', content: `[SYSTEM_ERROR: ${event.content}]` }]);
            }
          } catch { /* SSE parse error */ }
        }
      }
    } catch (err: unknown) {
      if (err instanceof Error && err.name === 'AbortError') {
        setHistory(prev => {
          const copy = [...prev];
          if (copy[copy.length - 1]?.role === 'assistant' && !copy[copy.length - 1].content) copy.pop();
          return copy;
        });
      } else {
        const msg = err instanceof Error ? err.message : 'Failed to connect to daemon';
        setHistory(prev => [...prev, { role: 'assistant', content: `[NETWORK_ERROR: ${msg}]` }]);
      }
    } finally {
      setLoading(false);
      abortControllerRef.current = null;
    }
  }, [prompt, loading, sessionId, loadToolCanvas, fetchTools]);

  const handleCancel       = () => abortControllerRef.current?.abort();
  const handleFormSubmit   = (e: React.FormEvent) => { e.preventDefault(); handleSend(); };
  const handleTextareaKey  = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); handleSend(); }
  };

  const handleBranchSession = async (messageIndex: number) => {
    try {
      const res = await fetch(`${API_BASE}/api/sessions/branch`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ source_session_id: sessionId, up_to_index: messageIndex }),
      });
      if (res.ok) {
        const data = await res.json();
        setSessionId(data.new_session_id);
        setHistory(prev => prev.slice(0, messageIndex + 1));
      }
    } catch { /* ignore */ }
  };

  const handleImportTool = async (file: File) => {
    const form = new FormData();
    form.append('archive', file);
    try {
      const res = await fetch(`${API_BASE}/api/tools/import`, { method: 'POST', body: form });
      if (res.ok) { await fetchTools(); setShowImportModal(false); }
      else alert('Import failed: ' + await res.text());
    } catch (err: unknown) {
      alert('Import error: ' + (err instanceof Error ? err.message : 'unknown'));
    }
  };

  const handleNewSession = useCallback(() => {
    const id = `session_${Date.now()}`;
    setSessionId(id);
    setHistory([{ role: 'assistant', content: 'New session started. What would you like to build?' }]);
    setExecutions({});
    setActiveHtml(''); setActiveJs(''); setActiveToolName('');
  }, []);

  const applyPreset = (preset: 'gemini' | 'openai' | 'ollama') => {
    if (preset === 'gemini')     { setApiBase('https://generativelanguage.googleapis.com/v1beta/openai'); setModelName('gemini-1.5-flash'); }
    else if (preset === 'openai'){ setApiBase('https://api.openai.com/v1'); setModelName('gpt-4o'); }
    else                         { setApiBase('http://localhost:11434/v1');  setModelName('llama3'); setApiKey(''); }
  };

  const handleSaveSetup = async () => {
    try {
      setLoading(true);
      const [resConfig, resSoul] = await Promise.all([
        fetch(`${API_BASE}/api/config`, {
          method: 'POST', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ api_key: apiKey, api_base: apiBase, model: modelName }),
        }),
        fetch(`${API_BASE}/api/soul`, {
          method: 'POST', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ content: soul }),
        }),
      ]);
      if (resConfig.ok && resSoul.ok) {
        setShowSetup(false);
        setHistory(prev => [...prev, { role: 'assistant', content: `[SYSTEM_NOTIFICATION: RUNTIME CONFIGURATION RELOADED SUCCESSFULLY]\nAPI Base: ${apiBase}\nModel: ${modelName}` }]);
        fetchTools();
      } else {
        alert('Configuration save failed. Check endpoint base and key formats.');
      }
    } catch (err: unknown) {
      alert('Error: ' + (err instanceof Error ? err.message : 'unknown'));
    } finally {
      setLoading(false);
    }
  };

  // ── Derived ────────────────────────────────────────────────────────────────

  const filteredTools = tools.filter(t =>
    t.manifest.name.toLowerCase().includes(searchQuery.toLowerCase()) ||
    t.manifest.description.toLowerCase().includes(searchQuery.toLowerCase())
  );

  // ── Render ─────────────────────────────────────────────────────────────────

  return (
    <div
      ref={containerRef}
      className="flex h-screen w-screen bg-void-deep text-ink font-mono overflow-hidden drafting-grid relative"
    >
      {/* Global Scan Line */}
      <div className="scan-line" />

      {/* Session browser sidebar */}
      {showSessionBrowser && (
        <SessionBrowser
          currentSessionId={sessionId}
          onSelect={id => { setSessionId(id); setHistory([]); setExecutions({}); }}
          onClose={() => setShowSessionBrowser(false)}
        />
      )}

      {/* ── LEFT PANEL: Chat ──────────────────────────────────────────────── */}
      <div
        className="h-full flex flex-col border-r border-blueprint/15 bg-void-deep/90 relative transition-none"
        style={{ width: `${splitPercent}%` }}
      >
        {/* Header */}
        <div className="h-14 border-b border-blueprint/15 flex items-center justify-between px-4 bg-void-light/60 backdrop-blur flex-shrink-0">
          <div className="flex items-center gap-2.5">
            <div
              className={`w-2 h-2 flex-shrink-0 ${
                daemonOnline === null ? 'bg-blueprint/40 animate-pulse' :
                daemonOnline ? 'bg-alert-success' : 'bg-red-500 animate-pulse'
              }`}
              title={daemonOnline === null ? 'Checking daemon...' : daemonOnline ? 'Daemon online' : 'Daemon offline'}
            />
            <span className="font-sans font-black text-xs uppercase tracking-widest text-blueprint text-glow">
              Forma Terminal v1.0
            </span>
            <button
              onClick={() => setShowSessionBrowser(p => !p)}
              className="text-[9px] text-blueprint/40 border border-blueprint/15 px-2 py-0.5 hover:text-blueprint hover:border-blueprint/40 transition-all truncate max-w-[110px]"
              title="Session browser"
            >
              {sessionId === 'session_default' ? 'DEFAULT' : sessionId.replace(/^session_/, '')}
            </button>
          </div>
          <div className="flex items-center gap-1.5">
            <button onClick={() => setShowCommandPalette(true)} className="p-1.5 border border-blueprint/20 text-blueprint hover:border-blueprint hover:bg-blueprint/10 transition-all" title="Command palette (Ctrl+K)">
              <Terminal size={12} />
            </button>
            <button onClick={() => setShowSessionBrowser(p => !p)} className="p-1.5 border border-blueprint/20 text-blueprint hover:border-blueprint hover:bg-blueprint/10 transition-all" title="Sessions">
              <MessageSquare size={12} />
            </button>
            <button onClick={() => setShowSetup(true)} className="p-1.5 border border-blueprint/20 text-blueprint hover:border-blueprint hover:bg-blueprint/10 transition-all" title="Settings">
              <Sliders size={12} />
            </button>
            <button onClick={fetchTools} className="p-1.5 border border-blueprint/20 text-blueprint hover:border-blueprint hover:bg-blueprint/10 transition-all" title="Reload registry">
              <RefreshCw size={12} className={loading ? 'animate-spin' : ''} />
            </button>
            <button
              onClick={() => setTheme(t => t === 'dark' ? 'light' : 'dark')}
              className="p-1.5 border border-blueprint/20 text-blueprint hover:border-blueprint hover:bg-blueprint/10 transition-all"
              title={theme === 'dark' ? 'Switch to light theme' : 'Switch to dark theme'}
            >
              {theme === 'dark' ? <Sun size={12} /> : <Moon size={12} />}
            </button>
          </div>
        </div>

        {/* Chat messages */}
        <div className="flex-1 overflow-y-auto p-5 space-y-5">
          {history.map((msg, idx) => {
            if (msg.role === 'assistant' && !msg.content) {
              const isLast = idx === history.length - 1;
              if (!isLast || !loading || buildingToolName) return null;
            }
            return (
              <ChatMessage
                key={idx}
                role={msg.role}
                content={msg.content}
                index={idx}
                isStreaming={loading && idx === history.length - 1}
                onBranch={msg.role !== 'tool' ? handleBranchSession : undefined}
              />
            );
          })}

          {/* Building animation */}
          {buildingToolName && (
            <div className="border border-blueprint/50 bg-blueprint/10 p-6 relative crosshairs animate-pulse flex flex-col items-center justify-center space-y-4 my-4 shadow-[0_0_15px_rgba(96,165,250,0.2)]">
              <div className="relative w-12 h-12 flex items-center justify-center">
                <RefreshCw size={24} className="animate-spin text-blueprint absolute" />
                <div className="absolute inset-0 border-2 border-dashed border-blueprint/40 rounded-full animate-[spin_3s_linear_reverse_infinite]" />
              </div>
              <div className="text-blueprint text-xs font-bold uppercase tracking-widest text-center">
                <span className="block text-[10px] text-blueprint/60 mb-1">
                  {buildingPhase === 'testing' ? 'RUNTIME VALIDATION' : 'JIT COMPILER ACTIVE'}
                </span>
                {buildingPhase === 'testing' ? 'RUNNING DIAGNOSTICS' : 'ASSEMBLING CAPABILITY'}: {buildingToolName}
              </div>
              <div className="w-48 bg-void-deep/80 h-1 mt-2 overflow-hidden border border-blueprint/20">
                <div className="bg-blueprint h-full w-1/3 shadow-[0_0_8px_rgba(96,165,250,0.8)] animate-progress-bar" />
              </div>
            </div>
          )}

          {/* Execution cards */}
          {Object.values(executions).map(exec => (
            <div
              key={exec.callId}
              className={`border border-blueprint/15 bg-void-light/50 relative crosshairs animate-slide-in overflow-hidden transition-all duration-500 ${exec.collapsed ? 'max-h-10' : 'max-h-96'}`}
            >
              <div
                className="flex items-center justify-between px-4 py-2 cursor-pointer"
                onClick={() => setExecutions(prev => ({
                  ...prev,
                  [exec.callId]: { ...prev[exec.callId], collapsed: !exec.collapsed },
                }))}
              >
                <div className="flex items-center gap-2 text-xs text-blueprint">
                  <Terminal size={11} />
                  <span className="uppercase tracking-wider font-bold">EXEC: {exec.name}</span>
                </div>
                <div className="flex items-center gap-2 text-[10px]">
                  <span className={`w-1.5 h-1.5 led-indicator ${
                    exec.status === 'running' ? 'bg-alert-warn' : exec.status === 'completed' ? 'bg-alert-success' : 'bg-red-500'
                  }`} />
                  <span className="uppercase text-blueprint/50 font-sans font-bold tracking-widest">{exec.status}</span>
                  {exec.collapsed ? <ChevronRight size={10} className="text-blueprint/40" /> : <ChevronDown size={10} className="text-blueprint/40" />}
                </div>
              </div>
              {!exec.collapsed && (
                <div className="px-4 pb-3 space-y-1.5 text-xs text-blueprint/70">
                  <div><span className="text-blueprint/30">ARGS &gt;</span> {JSON.stringify(exec.inputs)}</div>
                  {exec.output && (
                    <div className="mt-2 pt-2 border-t border-blueprint/5 bg-void-deep/50 p-2 max-h-40 overflow-y-auto">
                      <span className="text-blueprint/30">STDOUT &gt;</span>
                      <pre className="text-[11px] text-ink/80 whitespace-pre-wrap">{exec.output}</pre>
                    </div>
                  )}
                </div>
              )}
            </div>
          ))}

          <div ref={chatEndRef} />
        </div>

        {/* Input */}
        <form onSubmit={handleFormSubmit} className="border-t border-blueprint/15 bg-void-light/40 backdrop-blur flex-shrink-0">
          <div className="flex min-h-14 items-end">
            <textarea
              ref={textareaRef}
              value={prompt}
              onChange={e => setPrompt(e.target.value)}
              onKeyDown={handleTextareaKey}
              placeholder="ENTER INSTRUCTION — Shift+Enter for newline"
              rows={1}
              disabled={loading}
              className="flex-1 bg-void-deep/90 border-0 border-r border-blueprint/15 px-5 py-4 text-sm text-blueprint placeholder-blueprint/30 focus:outline-none focus:ring-1 focus:ring-blueprint/25 focus:bg-void-deep transition-all resize-none overflow-hidden leading-tight"
              style={{ minHeight: '3.5rem', maxHeight: '7.5rem' }}
            />
            {loading ? (
              <button
                type="button"
                onClick={handleCancel}
                className="h-14 px-5 bg-red-900/30 border-l border-red-500/30 text-red-400 hover:bg-red-900/50 transition-all flex items-center gap-2 text-xs uppercase font-sans font-bold flex-shrink-0"
              >
                <Square size={11} />
                STOP
              </button>
            ) : (
              <button
                type="submit"
                disabled={loading || !prompt.trim()}
                className="h-14 px-6 btn-cobalt active:scale-95 font-sans font-bold tracking-widest text-xs uppercase flex items-center gap-2 disabled:opacity-40 flex-shrink-0"
              >
                <Send size={11} />
                SEND
              </button>
            )}
          </div>
        </form>
      </div>

      {/* ── RESIZE HANDLE ─────────────────────────────────────────────────── */}
      <div
        className="resize-handle w-1.5 h-full bg-blueprint/10 hover:bg-blueprint/30 transition-colors flex-shrink-0 z-10"
        onMouseDown={() => {
          isDraggingRef.current = true;
          document.body.style.cursor     = 'col-resize';
          document.body.style.userSelect = 'none';
        }}
      />

      {/* ── RIGHT PANEL: Canvas ───────────────────────────────────────────── */}
      <div className="flex-1 h-full flex flex-col bg-void-deep/40 overflow-hidden min-w-0">

        {/* Canvas toolbar */}
        <div className="h-14 border-b border-blueprint/15 flex items-center justify-between px-5 bg-void-light/40 backdrop-blur flex-shrink-0">
          <div className="flex items-center gap-2.5">
            <Sliders size={13} className="text-blueprint" />
            <span className="font-sans text-xs font-bold uppercase tracking-widest text-blueprint text-glow">DRAFTING CANVAS // VISUALS</span>
          </div>
          <div className="flex items-center gap-2">
            {activeToolName && (
              <>
                <div className="flex items-center gap-1.5 text-[10px] text-blueprint/50 uppercase border border-blueprint/15 px-2.5 py-1 bg-blueprint/5">
                  <Cpu size={9} />
                  <span className="text-blueprint font-bold">{activeToolName}</span>
                </div>
                <button
                  onClick={() => { const next = !showLogs; setShowLogs(next); if (next) fetchToolLogs(activeToolName); }}
                  className={`flex items-center gap-1.5 text-[10px] uppercase border px-2.5 py-1 transition-all ${
                    showLogs ? 'border-blueprint/50 bg-blueprint/10 text-blueprint' : 'border-blueprint/15 bg-blueprint/5 text-blueprint/50 hover:text-blueprint hover:border-blueprint/40'
                  }`}
                >
                  <Terminal size={9} />
                  LOGS
                </button>
              </>
            )}
            <button
              onClick={() => setShowImportModal(true)}
              className="flex items-center gap-1.5 text-[10px] uppercase border border-blueprint/15 px-2.5 py-1 text-blueprint/50 hover:text-blueprint hover:border-blueprint/40 transition-all"
              title="Import tool (.tar.gz)"
            >
              <Upload size={9} />
              IMPORT
            </button>
            <button
              onClick={() => setShowTemplateGallery(true)}
              className="flex items-center gap-1.5 text-[10px] uppercase border border-blueprint/15 px-2.5 py-1 text-blueprint/50 hover:text-blueprint hover:border-blueprint/40 transition-all"
            >
              <Sparkles size={9} />
              TEMPLATES
            </button>
          </div>
        </div>

        {/* Logs panel */}
        {activeToolName && showLogs && (
          <div className="border-b border-blueprint/15 bg-void-deep/80 max-h-52 overflow-y-auto px-5 py-3 font-mono text-[11px] space-y-2 flex-shrink-0">
            {logsLoading ? (
              <div className="text-blueprint/50 uppercase tracking-widest">Loading execution logs...</div>
            ) : toolLogs.length === 0 ? (
              <div className="text-blueprint/30 uppercase tracking-widest">No execution logs recorded yet.</div>
            ) : (
              [...toolLogs].reverse().map((entry, idx) => (
                <div key={idx} className="border border-blueprint/10 bg-blueprint/5 p-2">
                  <div className="flex items-center justify-between text-[10px] uppercase tracking-widest mb-1">
                    <span className="text-blueprint/60">{entry.mode} · {new Date(entry.timestamp).toLocaleString()} · {entry.duration_ms}ms</span>
                    <span className={entry.success ? 'text-green-400' : 'text-red-400'}>
                      {entry.success ? 'SUCCESS' : entry.timed_out ? 'TIMEOUT' : `EXIT ${entry.exit_code}`}
                    </span>
                  </div>
                  {entry.stdout && <div className="text-blueprint/70 truncate">stdout: {entry.stdout}</div>}
                  {entry.stderr && <div className="text-red-400/80 truncate">stderr: {entry.stderr}</div>}
                  {entry.error  && <div className="text-red-400/80 truncate">error: {entry.error}</div>}
                </div>
              ))
            )}
          </div>
        )}

        {/* Dynamic canvas */}
        <div className="flex-1 flex flex-col p-5 overflow-hidden min-h-0">
          {activeHtml ? (
            <div className="flex-1 border border-blueprint/15 glass-panel relative flex flex-col animate-scale-in min-h-0">
              <div className="absolute top-0 left-0 w-3 h-3 border-t border-l border-blueprint/40" />
              <div className="absolute top-0 right-0 w-3 h-3 border-t border-r border-blueprint/40" />
              <div className="absolute bottom-0 left-0 w-3 h-3 border-b border-l border-blueprint/40" />
              <div className="absolute bottom-0 right-0 w-3 h-3 border-b border-r border-blueprint/40" />
              <div className="h-8 border-b border-blueprint/10 flex items-center justify-between px-3 bg-void-light/50 flex-shrink-0">
                <span className="text-[10px] text-blueprint/60 uppercase tracking-widest flex items-center gap-1.5">
                  <Layers size={9} />
                  Sandboxed JIT Execution Shell
                </span>
                <button onClick={() => { setActiveHtml(''); setActiveJs(''); setActiveToolName(''); }} className="text-[10px] text-blueprint/50 hover:text-blueprint transition-all uppercase">
                  CLEAR
                </button>
              </div>
              <div className="flex-1 bg-void-light/30 relative min-h-0">
                <iframe
                  title="JIT Execution Environment"
                  sandbox="allow-scripts"
                  srcDoc={`<!DOCTYPE html>
<html class="h-full">
  <head>
    <meta charset="utf-8">
    <script src="https://cdn.tailwindcss.com"></script>
    <script>
      window.executeTool = function(toolName, inputs) {
        return new Promise((resolve, reject) => {
          const requestId = Math.random().toString(36).substring(2);
          function handleResponse(event) {
            if (event.data?.type === 'executeToolResponse' && event.data.requestId === requestId) {
              window.removeEventListener('message', handleResponse);
              if (event.data.success) resolve(event.data.output);
              else reject(new Error(event.data.error));
            }
          }
          window.addEventListener('message', handleResponse);
          window.parent.postMessage({ type: 'executeTool', toolName, inputs, requestId }, '*');
        });
      };
    </script>
    <style>
      /* Glass Schematic design tokens — injected by host */
      :root {
        --gs-bg:        ${theme === 'light' ? '#EBF0FB' : '#080D19'};
        --gs-panel:     ${theme === 'light' ? '#F5F8FF' : '#0B1426'};
        --gs-ink:       ${theme === 'light' ? '#0B1426' : '#F8FAFC'};
        --gs-blueprint: ${theme === 'light' ? '#1B58FF' : '#60A5FA'};
        --gs-border:    ${theme === 'light' ? 'rgba(27,88,255,0.20)' : 'rgba(96,165,250,0.15)'};
        --gs-muted:     ${theme === 'light' ? 'rgba(27,88,255,0.08)' : 'rgba(96,165,250,0.08)'};
      }
      /* Glass Schematic mini design system */
      *, *::before, *::after { border-radius: 0 !important; box-sizing: border-box; }
      body { background-color: var(--gs-bg); color: var(--gs-ink); font-family: 'JetBrains Mono', monospace; padding: 16px; margin: 0; height: 100%; }
      input, select, textarea { background: var(--gs-panel); border: 1px solid var(--gs-border); color: var(--gs-ink); padding: 8px 12px; font-family: inherit; font-size: 12px; outline: none; width: 100%; transition: border-color 0.15s; }
      input:focus, select:focus, textarea:focus { border-color: var(--gs-blueprint); }
      button { background: var(--gs-blueprint); color: #fff; border: none; padding: 8px 16px; font-family: inherit; font-size: 11px; font-weight: bold; text-transform: uppercase; letter-spacing: 0.1em; cursor: pointer; transition: opacity 0.15s; }
      button:hover { opacity: 0.85; }
      button.outline { background: transparent; border: 1px solid var(--gs-blueprint); color: var(--gs-blueprint); }
      label { display: block; font-size: 10px; text-transform: uppercase; letter-spacing: 0.1em; color: var(--gs-blueprint); font-weight: bold; margin-bottom: 4px; }
      .panel { background: var(--gs-panel); border: 1px solid var(--gs-border); padding: 16px; }
      .muted { opacity: 0.5; }
      ::-webkit-scrollbar { width: 4px; }
      ::-webkit-scrollbar-thumb { background: var(--gs-border); }
    </style>
  </head>
  <body class="h-full">
    ${activeHtml}
    <script>
      try { ${activeJs} }
      catch(e) { document.body.innerHTML += '<div style="color:#FF5C00;margin-top:20px;font-size:12px;border:1px solid #FF5C00;padding:10px;">JIT EX_ERR: '+e.message+'</div>'; }
    </script>
  </body>
</html>`}
                  className="w-full h-full bg-transparent border-0"
                />
              </div>
            </div>
          ) : (
            <div className="flex-1 border border-blueprint/10 flex flex-col items-center justify-center relative bg-void-deep/20 animate-fade-in">
              <div className="absolute top-0 left-0 w-4 h-4 border-t border-l border-blueprint/25" />
              <div className="absolute top-0 right-0 w-4 h-4 border-t border-r border-blueprint/25" />
              <div className="absolute bottom-0 left-0 w-4 h-4 border-b border-l border-blueprint/25" />
              <div className="absolute bottom-0 right-0 w-4 h-4 border-b border-r border-blueprint/25" />
              <div className="max-w-md text-center p-6 space-y-5">
                <div className="relative w-32 h-32 mx-auto">
                  <div className="absolute inset-0 border border-blueprint/10 rounded-full animate-spin [animation-duration:30s]" />
                  <div className="absolute inset-4 border border-dashed border-blueprint/15 rounded-full" />
                  <div className="absolute top-1/2 left-0 w-full h-[1px] bg-blueprint/10" />
                  <div className="absolute left-1/2 top-0 w-[1px] h-full bg-blueprint/10" />
                  <div className="absolute inset-8 border border-blueprint/20 flex items-center justify-center rotate-45">
                    <Code2 size={32} className="text-blueprint animate-pulse" />
                  </div>
                </div>
                <div>
                  <h3 className="text-sm text-blueprint font-sans font-black uppercase tracking-widest mb-2">FORMA WORKSPACE</h3>
                  <p className="text-[11px] text-blueprint/50 leading-relaxed uppercase mb-4">
                    Instruct the terminal to synthesize a tool. Visual interfaces render here.
                  </p>
                  <button
                    onClick={() => setShowTemplateGallery(true)}
                    className="text-[10px] uppercase border border-blueprint/25 px-4 py-2 text-blueprint/60 hover:text-blueprint hover:border-blueprint/50 transition-all flex items-center gap-2 mx-auto"
                  >
                    <Sparkles size={10} />
                    BROWSE TEMPLATES
                  </button>
                </div>
              </div>
            </div>
          )}

          {/* Tool catalog */}
          <div className={`flex-shrink-0 border-t border-blueprint/15 pt-3 mt-4 flex flex-col ${activeHtml ? 'h-40' : 'h-48'}`}>
            <div className="flex items-center justify-between mb-2">
              <div className="text-[10px] text-blueprint/40 uppercase tracking-widest font-bold flex items-center gap-1.5">
                <Cpu size={9} />
                DISCOVERED CAPABILITIES ({filteredTools.length})
              </div>
              <input
                type="text"
                placeholder="SEARCH..."
                value={searchQuery}
                onChange={e => setSearchQuery(e.target.value)}
                className="w-40 bg-void-deep/50 border border-blueprint/15 px-2.5 py-1 text-[10px] text-blueprint placeholder-blueprint/35 focus:outline-none focus:border-blueprint focus:ring-1 focus:ring-blueprint/25 transition-all"
              />
            </div>
            <div className="flex-1 overflow-y-auto grid grid-cols-2 gap-2 pr-1">
              {filteredTools.length === 0 ? (
                <div className="col-span-2 flex items-center justify-center border border-dashed border-blueprint/10 text-[10px] text-blueprint/40 uppercase">
                  {tools.length === 0 ? 'NO JIT TOOLS INSTALLED' : 'NO MATCHES FOUND'}
                </div>
              ) : (
                filteredTools.map(t => {
                  const badge = detectLangBadge(t.manifest.execution_command);
                  return (
                    <div
                      key={t.manifest.name}
                      className={`p-2.5 border border-blueprint/15 bg-void-light/30 hover:border-blueprint/40 hover:bg-blueprint/5 cursor-pointer flex flex-col justify-between transition-all relative group crosshairs animate-slide-in ${
                        loadingToolName === t.manifest.name ? 'opacity-60 pointer-events-none' : ''
                      }`}
                      onClick={() => { setToolMenuOpen(null); loadToolCanvas(t.manifest.name); }}
                    >
                      <div>
                        <div className="flex items-center justify-between gap-1">
                          <div className="text-[11px] font-bold text-blueprint uppercase tracking-wide group-hover:text-ink truncate">
                            {t.manifest.name}
                          </div>
                          <div className="flex items-center gap-1 flex-shrink-0">
                            {badge && (
                              <span className={`text-[8px] border px-1 py-0.5 font-sans font-bold uppercase ${badge.color}`}>
                                {badge.label}
                              </span>
                            )}
                            <button
                              onClick={e => { e.stopPropagation(); setToolMenuOpen(prev => prev === t.manifest.name ? null : t.manifest.name); }}
                              className="p-0.5 text-blueprint/30 hover:text-blueprint transition-colors opacity-0 group-hover:opacity-100"
                            >
                              <MoreVertical size={10} />
                            </button>
                          </div>
                        </div>
                        <div className="text-[9px] text-blueprint/60 mt-0.5 line-clamp-2 uppercase">{t.manifest.description}</div>
                      </div>
                      {loadingToolName === t.manifest.name && (
                        <div className="absolute inset-0 flex items-center justify-center bg-void-deep/50">
                          <RefreshCw size={12} className="animate-spin text-blueprint" />
                        </div>
                      )}
                      {/* Dropdown */}
                      {toolMenuOpen === t.manifest.name && (
                        <div
                          className="absolute bottom-full right-0 mb-1 z-30 bg-void-light border border-blueprint/20 shadow-[0_0_20px_rgba(0,0,0,0.5)] min-w-[140px]"
                          onClick={e => e.stopPropagation()}
                        >
                          {[
                            { label: 'Load UI',     icon: <Play size={9} />,        action: () => { loadToolCanvas(t.manifest.name); setToolMenuOpen(null); } },
                            { label: 'View Source', icon: <Code2 size={9} />,       action: () => { setShowSourceViewer(t.manifest.name); setToolMenuOpen(null); } },
                            { label: 'Export',      icon: <ExternalLink size={9} />, action: () => { window.open(`${API_BASE}/api/tools/export/${encodeURIComponent(t.manifest.name)}`, '_blank'); setToolMenuOpen(null); } },
                          ].map(item => (
                            <button key={item.label} onClick={item.action} className="w-full text-left px-3 py-2 text-[10px] text-blueprint/70 hover:bg-blueprint/10 hover:text-blueprint transition-all flex items-center gap-2 uppercase">
                              {item.icon} {item.label}
                            </button>
                          ))}
                          <button onClick={() => { deleteTool(t.manifest.name); setToolMenuOpen(null); }} className="w-full text-left px-3 py-2 text-[10px] text-red-400/70 hover:bg-red-900/20 hover:text-red-400 transition-all flex items-center gap-2 uppercase border-t border-blueprint/10">
                            <Trash2 size={9} /> Delete
                          </button>
                        </div>
                      )}
                    </div>
                  );
                })
              )}
            </div>
          </div>
        </div>
      </div>

      {/* ── SETUP OVERLAY ────────────────────────────────────────────────── */}
      {showSetup && (
        <div className="absolute inset-0 z-50 bg-void-deep/85 backdrop-blur-md flex items-center justify-center p-6 animate-fade-in">
          <div className="w-[680px] max-h-[88vh] glass-panel border-blueprint relative flex flex-col crosshairs overflow-hidden animate-scale-in">
            <div className="absolute top-0 left-0 w-3 h-3 border-t border-l border-blueprint" />
            <div className="absolute top-0 right-0 w-3 h-3 border-t border-r border-blueprint" />
            <div className="absolute bottom-0 left-0 w-3 h-3 border-b border-l border-blueprint" />
            <div className="absolute bottom-0 right-0 w-3 h-3 border-b border-r border-blueprint" />
            <div className="h-12 border-b border-blueprint/15 flex items-center justify-between px-5 bg-void-light/80 backdrop-blur flex-shrink-0">
              <span className="font-sans font-black text-xs uppercase tracking-widest text-blueprint text-glow flex items-center gap-2">
                <Sliders size={13} />
                SYSTEM INITIALIZER // CONFIGURATION
              </span>
              {apiKey && <button onClick={() => setShowSetup(false)} className="text-xs text-blueprint/50 hover:text-blueprint uppercase">[CLOSE]</button>}
            </div>
            <div className="flex-1 overflow-y-auto p-5 space-y-5">
              <div className="space-y-2">
                <label className="text-[10px] text-blueprint/60 uppercase tracking-widest block font-sans font-bold">MODEL PROVIDER PRESET</label>
                <div className="grid grid-cols-3 gap-2">
                  {(['gemini', 'openai', 'ollama'] as const).map(p => (
                    <button key={p} onClick={() => applyPreset(p)} className="py-2 btn-sharp text-[10px]">
                      {p === 'gemini' ? 'Google Gemini' : p === 'openai' ? 'OpenAI GPT' : 'Local Ollama'}
                    </button>
                  ))}
                </div>
              </div>
              {([
                { label: 'API ENDPOINT BASE URL', value: apiBase,    set: setApiBase,    type: 'text',     ph: 'e.g., https://api.openai.com/v1'  },
                { label: 'API CONFIGURATION KEY', value: apiKey,     set: setApiKey,     type: 'password', ph: 'Enter API credential token...'    },
                { label: 'TARGET AI MODEL',        value: modelName,  set: setModelName,  type: 'text',     ph: 'e.g., gpt-4o or gemini-1.5-flash' },
              ] as const).map(f => (
                <div key={f.label} className="space-y-1.5">
                  <label className="text-[10px] text-blueprint/60 uppercase tracking-widest block font-sans font-bold">{f.label}</label>
                  <input type={f.type} value={f.value} onChange={e => f.set(e.target.value)} placeholder={f.ph}
                    className="w-full bg-void-deep/90 border border-blueprint/15 px-4 py-2 text-xs text-blueprint placeholder-blueprint/30 focus:border-blueprint focus:outline-none focus:ring-1 focus:ring-blueprint/25 transition-all"
                  />
                </div>
              ))}
              <div className="space-y-1.5 flex flex-col">
                <label className="text-[10px] text-blueprint/60 uppercase tracking-widest block font-sans font-bold">AGENT DIRECTIVE SYSTEM CORE (soul.md)</label>
                <textarea value={soul} onChange={e => setSoul(e.target.value)}
                  className="w-full bg-void-deep/90 border border-blueprint/15 px-4 py-3 text-[11px] text-ink/90 font-mono placeholder-blueprint/30 focus:border-blueprint focus:outline-none focus:ring-1 focus:ring-blueprint/25 resize-none leading-relaxed transition-all"
                  style={{ minHeight: '180px' }}
                />
              </div>
            </div>
            <div className="h-14 border-t border-blueprint/15 flex-shrink-0">
              <button onClick={handleSaveSetup} disabled={!apiBase || !modelName}
                className="w-full h-full btn-cobalt active:scale-95 font-sans font-bold tracking-widest text-xs uppercase flex items-center justify-center gap-2 disabled:opacity-40"
              >
                <Cpu size={13} />
                COMPILE & INITIALIZE SYSTEM
              </button>
            </div>
          </div>
        </div>
      )}

      {/* ── TEMPLATE GALLERY ─────────────────────────────────────────────── */}
      {showTemplateGallery && (
        <div className="fixed inset-0 z-50 bg-void-deep/85 backdrop-blur-md flex items-center justify-center p-6 animate-fade-in">
          <div className="w-[700px] max-h-[80vh] glass-panel border-blueprint/40 flex flex-col animate-scale-in overflow-hidden">
            <div className="h-12 border-b border-blueprint/15 flex items-center justify-between px-5 bg-void-light/80 flex-shrink-0">
              <div className="flex items-center gap-2 text-blueprint">
                <Sparkles size={13} />
                <span className="font-sans font-black text-xs uppercase tracking-widest text-glow">STARTER TEMPLATES</span>
              </div>
              <button onClick={() => setShowTemplateGallery(false)} className="text-blueprint/50 hover:text-blueprint transition-colors"><X size={14} /></button>
            </div>
            <p className="px-5 py-2.5 text-[10px] text-blueprint/50 uppercase border-b border-blueprint/10 flex-shrink-0">
              Click a template to auto-build that tool via the terminal.
            </p>
            <div className="flex-1 overflow-y-auto p-4 grid grid-cols-2 gap-3">
              {STARTER_TEMPLATES.map(t => (
                <button
                  key={t.label}
                  onClick={() => { setShowTemplateGallery(false); handleSend(t.prompt); }}
                  className="p-4 border border-blueprint/15 bg-void-light/30 hover:border-blueprint/50 hover:bg-blueprint/5 text-left transition-all crosshairs group"
                >
                  <div className="text-xl text-blueprint/50 mb-2 font-mono group-hover:text-blueprint transition-colors">{t.icon}</div>
                  <div className="text-xs font-bold text-ink uppercase tracking-wide mb-1">{t.label}</div>
                  <div className="text-[10px] text-blueprint/50 line-clamp-2 uppercase">{t.prompt.substring(0, 80)}...</div>
                </button>
              ))}
            </div>
          </div>
        </div>
      )}

      {/* ── IMPORT MODAL ─────────────────────────────────────────────────── */}
      {showImportModal && (
        <div className="fixed inset-0 z-50 bg-void-deep/85 backdrop-blur-md flex items-center justify-center p-6 animate-fade-in">
          <div className="w-[480px] glass-panel border-blueprint/40 flex flex-col animate-scale-in overflow-hidden">
            <div className="h-12 border-b border-blueprint/15 flex items-center justify-between px-5 bg-void-light/80 flex-shrink-0">
              <div className="flex items-center gap-2 text-blueprint"><Upload size={13} /><span className="font-sans font-black text-xs uppercase tracking-widest text-glow">IMPORT TOOL</span></div>
              <button onClick={() => setShowImportModal(false)} className="text-blueprint/50 hover:text-blueprint"><X size={14} /></button>
            </div>
            <div className="p-6 space-y-4">
              <p className="text-[11px] text-blueprint/60 uppercase leading-relaxed">
                Import a <code className="text-blueprint">.tar.gz</code> tool archive. It must contain a single tool directory with a <code className="text-blueprint">manifest.yaml</code>.
              </p>
              <div
                className="border-2 border-dashed border-blueprint/20 p-8 text-center hover:border-blueprint/40 transition-colors cursor-pointer"
                onClick={() => importFileRef.current?.click()}
                onDragOver={e => e.preventDefault()}
                onDrop={e => { e.preventDefault(); const f = e.dataTransfer.files[0]; if (f) handleImportTool(f); }}
              >
                <Upload size={24} className="text-blueprint/40 mx-auto mb-3" />
                <p className="text-[11px] text-blueprint/50 uppercase">Drop .tar.gz here or click to browse</p>
              </div>
              <input ref={importFileRef} type="file" accept=".tar.gz,.tgz" className="hidden"
                onChange={e => { const f = e.target.files?.[0]; if (f) handleImportTool(f); }}
              />
            </div>
          </div>
        </div>
      )}

      {/* ── SOURCE VIEWER ────────────────────────────────────────────────── */}
      {showSourceViewer && <SourceViewer toolName={showSourceViewer} onClose={() => setShowSourceViewer(null)} />}

      {/* ── COMMAND PALETTE ──────────────────────────────────────────────── */}
      {showCommandPalette && (
        <CommandPalette
          tools={tools}
          onClose={() => setShowCommandPalette(false)}
          onLoadTool={loadToolCanvas}
          onNewSession={handleNewSession}
          onOpenSettings={() => setShowSetup(true)}
          onSendPrompt={p => { setPrompt(p); setTimeout(() => textareaRef.current?.focus(), 50); }}
        />
      )}

      {/* ── DAEMON OFFLINE BANNER ────────────────────────────────────────── */}
      {daemonOnline === false && (
        <div className="absolute bottom-4 left-1/2 -translate-x-1/2 z-40 flex items-center gap-2.5 bg-red-950/80 border border-red-500/40 px-4 py-2 text-[11px] text-red-400 uppercase tracking-wider backdrop-blur">
          <WifiOff size={11} />
          Daemon offline — start <code className="font-mono">./dist/forma</code>
          <button onClick={() => { fetchTools(); fetchConfigAndSoul(); }} className="text-red-300 hover:text-red-100 underline ml-1">retry</button>
        </div>
      )}

      {/* ── DAEMON ONLINE TOAST (brief) ───────────────────────────────────── */}
      {showOnlineToast && (
        <div className="absolute bottom-4 right-4 z-40 flex items-center gap-2 bg-green-950/60 border border-green-500/30 px-3 py-1.5 text-[10px] text-green-400 uppercase tracking-wider backdrop-blur animate-fade-in pointer-events-none">
          <Wifi size={9} />
          Daemon online
        </div>
      )}
    </div>
  );
}
