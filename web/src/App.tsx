import React, { useState, useEffect, useRef } from 'react';
import { 
  Terminal, 
  Cpu, 
  RefreshCw, 
  Send, 
  Sliders, 
  Layers, 
  ExternalLink,
  Code2
} from 'lucide-react';

interface Tool {
  dir: string;
  manifest: {
    name: string;
    description: string;
    input_schema: any;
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
  inputs: any;
  output?: string;
  status: 'running' | 'completed' | 'failed';
}

export default function App() {
  const [sessionId] = useState<string>('session_default');
  const [prompt, setPrompt] = useState<string>('');
  const [history, setHistory] = useState<Message[]>([]);
  const [tools, setTools] = useState<Tool[]>([]);
  const [loading, setLoading] = useState<boolean>(false);
  const [buildingToolName, setBuildingToolName] = useState<string | null>(null);
  const [buildingPhase, setBuildingPhase] = useState<'building' | 'testing'>('building');
  
  // Streaming tool executions
  const [executions, setExecutions] = useState<Record<string, ActiveToolExecution>>({});
  
  // JIT UI render state
  const [activeHtml, setActiveHtml] = useState<string>('');
  const [activeJs, setActiveJs] = useState<string>('');
  const [activeToolName, setActiveToolName] = useState<string>('');

  // Execution log viewer state
  const [toolLogs, setToolLogs] = useState<ExecutionLogEntry[]>([]);
  const [showLogs, setShowLogs] = useState<boolean>(false);
  const [logsLoading, setLogsLoading] = useState<boolean>(false);

  // Tool search query
  const [searchQuery, setSearchQuery] = useState<string>('');

  // Config & Soul Editor state
  const [apiKey, setApiKey] = useState<string>('');
  const [apiBase, setApiBase] = useState<string>('');
  const [modelName, setModelName] = useState<string>('');
  const [soul, setSoul] = useState<string>('');
  const [showSetup, setShowSetup] = useState<boolean>(false);

  const chatEndRef = useRef<HTMLDivElement>(null);

  // Load registered tools from Go daemon
  const fetchTools = async () => {
    try {
      const res = await fetch('http://localhost:4141/api/tools');
      if (res.ok) {
        const data: Tool[] = await res.json();
        setTools(data);
      }
    } catch (err) {
      console.error("Failed to load tools registry", err);
    }
  };

  // Load configuration and soul on launch
  const fetchConfigAndSoul = async () => {
    try {
      const resConfig = await fetch('http://localhost:4141/api/config');
      if (resConfig.ok) {
        const configData = await resConfig.json();
        setApiKey(configData.api_key || '');
        setApiBase(configData.api_base || '');
        setModelName(configData.model || '');
        
        // Show setup overlay if no key is configured on first launch
        if (!configData.api_key) {
          setShowSetup(true);
        }
      }
      
      const resSoul = await fetch('http://localhost:4141/api/soul');
      if (resSoul.ok) {
        const soulData = await resSoul.json();
        setSoul(soulData.content || `# System Persona Directives
 
- Name: Forma
- Core Philosophy: Build simple, robust, high-performance JIT tools. Bypasses extra structures.
- Tone: Technical, sharp, monospaced, concise, and direct.
`);
      }
    } catch (err) {
      console.error("Failed to load config or soul directives on startup:", err);
    }
  };

  const applyPreset = (preset: 'gemini' | 'openai' | 'ollama') => {
    if (preset === 'gemini') {
      setApiBase('https://generativelanguage.googleapis.com/v1beta/openai');
      setModelName('gemini-1.5-flash');
    } else if (preset === 'openai') {
      setApiBase('https://api.openai.com/v1');
      setModelName('gpt-4o');
    } else if (preset === 'ollama') {
      setApiBase('http://localhost:11434/v1');
      setModelName('llama3');
      setApiKey(''); // Ollama usually doesn't need key
    }
  };

  const handleSaveSetup = async () => {
    try {
      setLoading(true);

      const resConfig = await fetch('http://localhost:4141/api/config', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          api_key: apiKey,
          api_base: apiBase,
          model: modelName
        })
      });

      const resSoul = await fetch('http://localhost:4141/api/soul', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ content: soul })
      });

      if (resConfig.ok && resSoul.ok) {
        setShowSetup(false);
        setHistory(prev => [
          ...prev,
          { 
            role: 'assistant', 
            content: `[SYSTEM_NOTIFICATION: RUNTIME CONFIGURATION RELOADED SUCCESSFULLY]\nAPI Base: ${apiBase}\nModel: ${modelName}\nSoul instruction matrix compiled and indexed into RAG vectors.` 
          }
        ]);
        fetchTools();
      } else {
        alert("Configuration save failed. Please check endpoint base and key formats.");
      }
    } catch (err: any) {
      alert("Error initializing configuration: " + err.message);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    fetchTools();
    fetchConfigAndSoul();
    // Pre-populate chat history with system welcome message
    setHistory([
      { 
        role: 'assistant', 
        content: "SYSTEM INITIALIZED // WELCOME TO FORMA.\nI am your JIT engineering assistant. I can synthesize software tools on-the-fly and execute standard terminal tools. What would you like to build or run?" 
      }
    ]);
  }, []);

  useEffect(() => {
    const handleMessage = async (event: MessageEvent) => {
      if (event.data && event.data.type === 'executeTool') {
        const { toolName, inputs, requestId } = event.data;
        try {
          const res = await fetch('http://localhost:4141/api/tools/execute', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ tool_name: toolName, inputs })
          });
          if (res.ok) {
            const data = await res.json();
            (event.source as Window).postMessage({
              type: 'executeToolResponse',
              requestId,
              success: true,
              output: data.output
            }, '*');
          } else {
            const text = await res.text();
            (event.source as Window).postMessage({
              type: 'executeToolResponse',
              requestId,
              success: false,
              error: text
            }, '*');
          }
        } catch (err: any) {
          (event.source as Window).postMessage({
            type: 'executeToolResponse',
            requestId,
            success: false,
            error: err.message
          }, '*');
        }
      }
    };

    window.addEventListener('message', handleMessage);
    return () => window.removeEventListener('message', handleMessage);
  }, []);

  useEffect(() => {
    chatEndRef.current?.scrollIntoView({ behavior: 'smooth' });
  }, [history, executions]);

  const handleSend = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!prompt.trim() || loading) return;

    const userPrompt = prompt;
    setPrompt('');
    setLoading(true);
    setHistory(prev => [...prev, { role: 'user', content: userPrompt }]);

    // Add placeholder assistant turn to stream tokens into
    setHistory(prev => [...prev, { role: 'assistant', content: '' }]);

    try {
      const response = await fetch('http://localhost:4141/api/chat', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ prompt: userPrompt, session_id: sessionId })
      });

      if (!response.body) {
        throw new Error("No response body available for streaming.");
      }

      const reader = response.body.getReader();
      const decoder = new TextDecoder();
      let buffer = "";

      while (true) {
        const { value, done } = await reader.read();
        if (done) break;

        buffer += decoder.decode(value, { stream: true });
        const lines = buffer.split("\n\n");
        buffer = lines.pop() || "";

        for (const line of lines) {
          if (line.startsWith("data: ")) {
            const jsonStr = line.slice(6);
            try {
              const event = JSON.parse(jsonStr);

              if (event.type === 'message') {
                setHistory(prev => {
                  const copy = [...prev];
                  const last = copy[copy.length - 1];
                  if (!last || last.role !== 'assistant') {
                    copy.push({ role: 'assistant', content: event.content || '' });
                  } else {
                    last.content += event.content || '';
                  }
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
                    [payload.call_id]: {
                      callId: payload.call_id,
                      name: payload.tool_name,
                      inputs: payload.inputs,
                      status: 'running'
                    }
                  }));
                }
              } else if (event.type === 'tool_end') {
                const payload = JSON.parse(event.content);
                if (payload.tool_name === 'forma_test_tool') {
                  setBuildingToolName(null);
                  setBuildingPhase('building');
                }
                if (payload.tool_name === 'forma_register_tool') {
                  setBuildingToolName(null);
                  if (payload.output) {
                    try {
                      const parsed = JSON.parse(payload.output);
                      if (parsed.status === 'success' && parsed.registered_tool) {
                        loadToolCanvas(parsed.registered_tool);
                      }
                    } catch (e) {
                      console.error("Failed to parse forma_register_tool output", e);
                    }
                  }
                }
                
                if (!payload.tool_name.startsWith('forma_')) {
                  setExecutions(prev => ({
                    ...prev,
                    [payload.call_id]: {
                      ...prev[payload.call_id],
                      output: payload.output,
                      status: 'completed'
                    }
                  }));
                }

                // Check if the tool finished and has an HTML payload inside its execution folder
                // We'll also scan if the output contains ui HTML/JS markings to load on the Canvas.
                // For instance, let's load any newly registered tool's UI if it's returning code!
                if (payload.output) {
                  try {
                    const parsed = JSON.parse(payload.output);
                    if (parsed.ui_html || parsed.ui_js) {
                      setActiveHtml(parsed.ui_html || '');
                      setActiveJs(parsed.ui_js || '');
                      setActiveToolName(payload.tool_name);
                    }
                  } catch {
                    // Try parsing as simple markdown or regex
                    if (payload.output.includes("<!DOCTYPE html>") || payload.output.includes("<html>")) {
                      setActiveHtml(payload.output);
                      setActiveJs('');
                      setActiveToolName(payload.tool_name);
                    }
                  }
                }
              } else if (event.type === 'done') {
                // Hot reload tools list on completion in case a tool was registered
                fetchTools();
              } else if (event.type === 'error') {
                setBuildingToolName(null);
                setHistory(prev => [
                  ...prev,
                  { role: 'assistant', content: `[SYSTEM_ERROR: ${event.content}]` }
                ]);
              }
            } catch (err) {
              console.error("SSE parse error", err);
            }
          }
        }
      }
    } catch (err: any) {
      console.error(err);
      setHistory(prev => [
        ...prev,
        { role: 'assistant', content: `[NETWORK_ERROR: ${err?.message || "Failed to connect to daemon"}]` }
      ]);
    } finally {
      setLoading(false);
    }
  };

  // Fetch recent execution logs for the active tool (test runs + real invocations)
  const fetchToolLogs = async (toolName: string) => {
    setLogsLoading(true);
    try {
      const res = await fetch(`http://localhost:4141/api/tools/logs/${encodeURIComponent(toolName)}?limit=10`);
      if (res.ok) {
        const data = await res.json();
        setToolLogs(data.logs || []);
      }
    } catch (err) {
      console.error("Failed to load tool logs", err);
    } finally {
      setLogsLoading(false);
    }
  };

  // Safe manual loader for clicking tool to view/test its JIT visualizer
  const loadToolCanvas = async (toolName: string) => {
    setShowLogs(false);
    setToolLogs([]);
    try {
      const res = await fetch(`http://localhost:4141/api/tools/ui/${encodeURIComponent(toolName)}`);
      if (res.ok) {
        const data = await res.json();
        setActiveToolName(toolName);
        setActiveHtml(data.ui_html || '');
        setActiveJs(data.ui_js || '');
      } else {
        // Fallback placeholder if tool can't be fetched or has no UI
        setActiveToolName(toolName);
        setActiveHtml(`<div class="p-6 text-center"><h2 class="text-blueprint text-xl uppercase tracking-wider mb-2">${toolName}</h2><p class="text-gray-400">Tool loaded. Simply request the assistant to execute it, or ask the assistant to update its interface.</p></div>`);
        setActiveJs('');
      }
    } catch (err) {
      console.error(err);
      // Fallback placeholder
      setActiveToolName(toolName);
      setActiveHtml(`<div class="p-6 text-center"><h2 class="text-blueprint text-xl uppercase tracking-wider mb-2">${toolName}</h2><p class="text-gray-400">Tool loaded. Simply request the assistant to execute it, or ask the assistant to update its interface.</p></div>`);
      setActiveJs('');
    }
  };

  // Search filter implementation
  const filteredTools = tools.filter(t => 
    t.manifest.name.toLowerCase().includes(searchQuery.toLowerCase()) ||
    t.manifest.description.toLowerCase().includes(searchQuery.toLowerCase())
  );

  return (
    <div className="flex h-screen w-screen bg-void-deep text-ink font-mono overflow-hidden drafting-grid relative">
      {/* Global Scan Line Overlay */}
      <div className="scan-line" />
      
      {/* LEFT PANEL: Chat terminal */}
      <div className="w-[45%] h-full flex flex-col border-r border-blueprint/15 bg-void-deep/90 relative transition-all duration-300">
        {/* Panel Header */}
        <div className="h-14 border-b border-blueprint/15 flex items-center justify-between px-6 bg-void-light/60 backdrop-blur">
          <div className="flex items-center gap-3">
            <div className="w-2.5 h-2.5 bg-blueprint animate-pulse rounded-none" />
              <span className="font-sans font-black text-sm uppercase tracking-widest text-blueprint text-glow">Forma Terminal v1.0</span>
          </div>
          <div className="flex items-center gap-2">
            <button 
              onClick={() => setShowSetup(true)} 
              className="p-1.5 border border-blueprint/20 text-blueprint hover:border-blueprint hover:bg-blueprint/10 transition-all hover:scale-105 active:scale-95 duration-200"
              title="Configure Model & Soul Directives"
            >
              <Sliders size={14} className="transition-transform duration-300 hover:rotate-12" />
            </button>
            <button 
              onClick={fetchTools} 
              className="p-1.5 border border-blueprint/20 text-blueprint hover:border-blueprint hover:bg-blueprint/10 transition-all hover:scale-105 active:scale-95 duration-200"
              title="Reload registry"
            >
              <RefreshCw size={14} className={`transition-transform duration-500 hover:rotate-180 ${loading ? 'animate-spin' : ''}`} />
            </button>
          </div>
        </div>

        {/* Scrollable Chat Area */}
        <div className="flex-1 overflow-y-auto p-6 space-y-6">
          {history.map((msg, idx) => {
            if (msg.role === 'assistant' && !msg.content) {
              const isLast = idx === history.length - 1;
              if (!isLast || !loading || buildingToolName) {
                return null;
              }
            }
            return (
              <div 
                key={idx} 
                className={`flex flex-col animate-slide-in ${msg.role === 'user' ? 'items-end' : 'items-start'}`}
              >
                <div className="text-[10px] text-blueprint/40 uppercase tracking-widest mb-1">
                  {msg.role === 'user' ? 'USER // COMM' : 'FORMA // DAEMON'}
                </div>
                <div className={`p-4 max-w-[90%] whitespace-pre-wrap leading-relaxed ${
                  msg.role === 'user' 
                    ? 'bg-blueprint/5 border border-blueprint/20 text-blueprint' 
                    : 'glass-panel glass-panel-accent text-ink'
                } crosshairs relative`}>
                  {msg.content || (loading && idx === history.length - 1 ? (
                    <span className="inline-block w-2 h-4 bg-blueprint animate-pulse" />
                  ) : null)}
                </div>
              </div>
            );
          })}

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
                <div className="bg-blueprint h-full w-1/3 shadow-[0_0_8px_rgba(96,165,250,0.8)]" style={{animation: "translateX 1.5s ease-in-out infinite alternate"}} />
              </div>
              <style>{`
                @keyframes translateX {
                  0% { transform: translateX(-100%); }
                  100% { transform: translateX(300%); }
                }
              `}</style>
            </div>
          )}

          {/* Render Active Subprocess Executions */}
          {Object.values(executions).map((exec) => (
            <div key={exec.callId} className="border border-blueprint/15 bg-void-light/50 p-4 relative crosshairs animate-slide-in">
              <div className="flex items-center justify-between border-b border-blueprint/10 pb-2 mb-2">
                <div className="flex items-center gap-2 text-xs text-blueprint">
                  <Terminal size={12} />
                  <span className="uppercase tracking-wider font-bold">EXEC: {exec.name}</span>
                </div>
                <div className="text-[10px] flex items-center gap-1.5">
                  <span className={`w-1.5 h-1.5 led-indicator ${
                    exec.status === 'running' ? 'bg-alert-warn text-alert-warn' : 
                    exec.status === 'completed' ? 'bg-alert-success text-alert-success' : 'bg-red-500 text-red-500'
                  }`} />
                  <span className="uppercase text-blueprint/50 font-sans font-bold tracking-widest">{exec.status}</span>
                </div>
              </div>
              <div className="space-y-1.5 text-xs text-blueprint/70">
                <div><span className="text-blueprint/30">ARGS &gt;</span> {JSON.stringify(exec.inputs)}</div>
                {exec.output && (
                  <div className="mt-2 pt-2 border-t border-blueprint/5 bg-void-deep/50 p-2 max-h-40 overflow-y-auto animate-slide-in">
                    <span className="text-blueprint/30">STDOUT &gt;</span>
                    <pre className="text-[11px] text-ink/80 whitespace-pre-wrap">{exec.output}</pre>
                  </div>
                )}
              </div>
            </div>
          ))}
          <div ref={chatEndRef} />
        </div>

        {/* Chat Input form */}
        <form onSubmit={handleSend} className="border-t border-blueprint/15 bg-void-light/40 backdrop-blur">
          <div className="flex h-14">
            <input
              type="text"
              value={prompt}
              onChange={(e) => setPrompt(e.target.value)}
              placeholder="ENTER INSTRUCTION (e.g., 'create a tool that calculates hashsum')"
              className="flex-1 h-full bg-void-deep/90 border-0 border-r border-blueprint/15 px-6 text-sm text-blueprint placeholder-blueprint/30 focus:outline-none focus:ring-1 focus:ring-blueprint/25 focus:bg-void-deep transition-all duration-200"
              disabled={loading}
            />
            <button
              type="submit"
              disabled={loading || !prompt.trim()}
              className="h-full px-8 btn-cobalt active:scale-95 text-ink font-sans font-bold tracking-widest text-xs uppercase flex items-center gap-2 disabled:opacity-40"
            >
              <Send size={12} />
              SEND
            </button>
          </div>
        </form>
      </div>

      {/* RIGHT PANEL: Dynamic canvas & visual drafting environment */}
      <div className="flex-1 h-full flex flex-col bg-void-deep/40 transition-all duration-300">
        
        {/* Canvas Toolbar */}
        <div className="h-14 border-b border-blueprint/15 flex items-center justify-between px-6 bg-void-light/40 backdrop-blur">
          <div className="flex items-center gap-2.5">
            <Sliders size={14} className="text-blueprint" />
            <span className="font-sans text-xs font-bold uppercase tracking-widest text-blueprint text-glow">DRAFTING CANVAS // VISUALS</span>
          </div>
          {activeToolName && (
            <div className="flex items-center gap-2">
              <div className="flex items-center gap-2 text-[11px] text-blueprint/50 uppercase border border-blueprint/15 px-2.5 py-1 bg-blueprint/5 animate-fade-in">
                <Cpu size={10} />
                ACTIVE TOOL: <span className="text-blueprint font-bold">{activeToolName}</span>
              </div>
              <button
                onClick={() => {
                  const next = !showLogs;
                  setShowLogs(next);
                  if (next) fetchToolLogs(activeToolName);
                }}
                className={`flex items-center gap-1.5 text-[11px] uppercase border px-2.5 py-1 transition-all ${
                  showLogs
                    ? 'border-blueprint/50 bg-blueprint/10 text-blueprint'
                    : 'border-blueprint/15 bg-blueprint/5 text-blueprint/50 hover:text-blueprint hover:border-blueprint/40'
                }`}
              >
                <Terminal size={10} />
                LOGS
              </button>
            </div>
          )}
        </div>

        {/* Execution Log Panel */}
        {activeToolName && showLogs && (
          <div className="border-b border-blueprint/15 bg-void-deep/80 max-h-56 overflow-y-auto px-6 py-3 font-mono text-[11px] space-y-2">
            {logsLoading ? (
              <div className="text-blueprint/50 uppercase tracking-widest">Loading execution logs...</div>
            ) : toolLogs.length === 0 ? (
              <div className="text-blueprint/30 uppercase tracking-widest">No execution logs recorded yet.</div>
            ) : (
              [...toolLogs].reverse().map((entry, idx) => (
                <div key={idx} className="border border-blueprint/10 bg-blueprint/5 p-2">
                  <div className="flex items-center justify-between text-[10px] uppercase tracking-widest mb-1">
                    <span className="text-blueprint/60">
                      {entry.mode} &middot; {new Date(entry.timestamp).toLocaleString()} &middot; {entry.duration_ms}ms
                    </span>
                    <span className={entry.success ? 'text-green-400' : 'text-red-400'}>
                      {entry.success ? 'SUCCESS' : entry.timed_out ? 'TIMEOUT' : `EXIT ${entry.exit_code}`}
                    </span>
                  </div>
                  {entry.stdout && (
                    <div className="text-blueprint/70 truncate" title={entry.stdout}>stdout: {entry.stdout}</div>
                  )}
                  {entry.stderr && (
                    <div className="text-red-400/80 truncate" title={entry.stderr}>stderr: {entry.stderr}</div>
                  )}
                  {entry.error && (
                    <div className="text-red-400/80 truncate" title={entry.error}>error: {entry.error}</div>
                  )}
                </div>
              ))
            )}
          </div>
        )}

        {/* Dynamic Canvas Space */}
        <div className="flex-1 p-6 flex flex-col relative overflow-hidden">
          {activeHtml ? (
            <div className="flex-1 border border-blueprint/15 glass-panel relative flex flex-col animate-scale-in">
              {/* Iframe container with CAD framing border brackets */}
              <div className="absolute top-0 left-0 w-3 h-3 border-t border-l border-blueprint/40" />
              <div className="absolute top-0 right-0 w-3 h-3 border-t border-r border-blueprint/40" />
              <div className="absolute bottom-0 left-0 w-3 h-3 border-b border-l border-blueprint/40" />
              <div className="absolute bottom-0 right-0 w-3 h-3 border-b border-r border-blueprint/40" />
              
              <div className="h-8 border-b border-blueprint/10 flex items-center justify-between px-4 bg-void-light/50">
                <span className="text-[10px] text-blueprint/60 uppercase tracking-widest flex items-center gap-1.5">
                  <Layers size={10} />
                  Sandboxed JIT Execution Shell
                </span>
                <button 
                  onClick={() => { setActiveHtml(''); setActiveJs(''); setActiveToolName(''); }} 
                  className="text-[10px] text-blueprint/50 hover:text-blueprint hover:scale-105 active:scale-95 transition-all uppercase"
                >
                  CLEAR
                </button>
              </div>
              <div className="flex-1 bg-void-light/30 relative">
                <iframe
                  title="JIT Execution Environment"
                  sandbox="allow-scripts"
                  srcDoc={`
                    <!DOCTYPE html>
                    <html class="h-full">
                      <head>
                        <meta charset="utf-8">
                        <script>window.__REACT_DEVTOOLS_GLOBAL_HOOK__ = { isDisabled: true };</script>
                        <script src="https://cdn.tailwindcss.com"></script>
                        <script>
                          window.executeTool = function(toolName, inputs) {
                            return new Promise((resolve, reject) => {
                              const requestId = Math.random().toString(36).substring(2);
                              
                              function handleResponse(event) {
                                if (event.data && event.data.type === 'executeToolResponse' && event.data.requestId === requestId) {
                                  window.removeEventListener('message', handleResponse);
                                  if (event.data.success) {
                                    resolve(event.data.output);
                                  } else {
                                    reject(new Error(event.data.error));
                                  }
                                }
                              }
                              
                              window.addEventListener('message', handleResponse);
                              window.parent.postMessage({
                                type: 'executeTool',
                                toolName,
                                inputs,
                                requestId
                              }, '*');
                            });
                          };
                        </script>
                        <style>
                          body {
                            background-color: #0B1426;
                            color: #F8FAFC;
                            font-family: monospace;
                            padding: 16px;
                            margin: 0;
                            height: 100%;
                          }
                          ::-webkit-scrollbar {
                            width: 4px;
                          }
                          ::-webkit-scrollbar-thumb {
                            background: rgba(96, 165, 250, 0.2);
                          }
                        </style>
                      </head>
                      <body class="h-full">
                        ${activeHtml}
                        <script>
                          try {
                            ${activeJs}
                          } catch (e) {
                            document.body.innerHTML += '<div style="color:#FF5C00; margin-top:20px; font-family:monospace; font-size:12px; border:1px solid #FF5C00; padding:10px;">JIT EX_ERR: ' + e.message + '</div>';
                          }
                        </script>
                      </body>
                    </html>
                  `}
                  className="w-full h-full bg-transparent border-0"
                />
              </div>
            </div>
          ) : (
            /* Empty Draft Workspace Canvas (Symmetric Wireframe Graphic) */
            <div className="flex-1 border border-blueprint/10 flex flex-col items-center justify-center relative bg-void-deep/20 animate-fade-in">
              <div className="absolute top-0 left-0 w-4 h-4 border-t border-l border-blueprint/25" />
              <div className="absolute top-0 right-0 w-4 h-4 border-t border-r border-blueprint/25" />
              <div className="absolute bottom-0 left-0 w-4 h-4 border-b border-l border-blueprint/25" />
              <div className="absolute bottom-0 right-0 w-4 h-4 border-b border-r border-blueprint/25" />
              
              <div className="max-w-md text-center p-6 space-y-6">
                {/* Mechanical Compass/Wireframe vector logo representation */}
                <div className="relative w-40 h-40 mx-auto">
                  <div className="absolute inset-0 border border-blueprint/10 rounded-full animate-spin [animation-duration:30s]" />
                  <div className="absolute inset-4 border border-dashed border-blueprint/15 rounded-full" />
                  <div className="absolute top-1/2 left-0 w-full h-[1px] bg-blueprint/10" />
                  <div className="absolute left-1/2 top-0 w-[1px] h-full bg-blueprint/10" />
                  <div className="absolute inset-10 border border-blueprint/20 flex items-center justify-center rotate-45">
                    <Code2 size={40} className="text-blueprint animate-pulse" />
                  </div>
                </div>

                <div className="space-y-2">
                  <h3 className="text-base text-blueprint font-sans font-black uppercase tracking-widest">FORMA WORKSPACE</h3>
                  <p className="text-xs text-blueprint/50 max-w-sm mx-auto leading-relaxed uppercase">
                    Connect an LLM provider and instruct the Terminal to build capabilities. Visual tool UIs will register and render here dynamically.
                  </p>
                </div>
              </div>
            </div>
          )}

          {/* JIT Tools Catalog (Grid layout at the bottom of the canvas) */}
          <div className="h-52 mt-6 border-t border-blueprint/15 pt-4 flex flex-col">
            <div className="flex items-center justify-between mb-3">
              <div className="text-[10px] text-blueprint/40 uppercase tracking-widest font-bold flex items-center gap-1.5">
                <Cpu size={10} />
                DISCOVERED CAPABILITIES ({filteredTools.length})
              </div>
              <input
                type="text"
                placeholder="SEARCH CAPABILITIES..."
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                className="w-48 bg-void-deep/50 border border-blueprint/15 px-3 py-1 text-[10px] text-blueprint placeholder-blueprint/35 focus:outline-none focus:border-blueprint focus:ring-1 focus:ring-blueprint/25 transition-all duration-200"
              />
            </div>
            <div className="flex-1 overflow-y-auto grid grid-cols-2 gap-3 pr-2">
              {filteredTools.length === 0 ? (
                <div className="col-span-2 flex items-center justify-center border border-dashed border-blueprint/10 text-xs text-blueprint/40 uppercase">
                  {tools.length === 0 ? "NO JIT TOOLS INSTALLED" : "NO MATCHES FOUND"}
                </div>
              ) : (
                filteredTools.map((t) => (
                  <div 
                    key={t.manifest.name} 
                    onClick={() => loadToolCanvas(t.manifest.name)}
                    className="p-3 border border-blueprint/15 bg-void-light/30 hover:border-blueprint/40 hover:bg-blueprint/5 cursor-pointer flex flex-col justify-between transition-all relative group crosshairs animate-slide-in"
                  >
                    <div>
                      <div className="text-xs font-bold text-blueprint uppercase tracking-wider group-hover:text-ink">{t.manifest.name}</div>
                      <div className="text-[10px] text-blueprint/65 mt-1 line-clamp-2 uppercase">{t.manifest.description}</div>
                    </div>
                    <div className="flex items-center justify-between mt-2 pt-2 border-t border-blueprint/5 text-[9px] text-blueprint/40">
                      <span>CMD: {t.manifest.execution_command}</span>
                      <ExternalLink size={8} />
                    </div>
                  </div>
                ))
              )}
            </div>
          </div>
        </div>

      </div>

      {showSetup && (
        <div className="absolute inset-0 z-50 bg-void-deep/85 backdrop-blur-md flex items-center justify-center p-6 animate-fade-in">
          <div className="w-[700px] h-[85vh] glass-panel border-blueprint relative flex flex-col crosshairs overflow-hidden animate-scale-in">
            <div className="absolute top-0 left-0 w-3 h-3 border-t border-l border-blueprint" />
            <div className="absolute top-0 right-0 w-3 h-3 border-t border-r border-blueprint" />
            <div className="absolute bottom-0 left-0 w-3 h-3 border-b border-l border-blueprint" />
            <div className="absolute bottom-0 right-0 w-3 h-3 border-b border-r border-blueprint" />

            {/* Header */}
            <div className="h-12 border-b border-blueprint/15 flex items-center justify-between px-6 bg-void-light/80 backdrop-blur">
              <span className="font-sans font-black text-sm uppercase tracking-widest text-blueprint text-glow flex items-center gap-2">
                <Sliders size={14} />
                SYSTEM INITIALIZER // CONFIGURATION PANEL
              </span>
              {apiKey && (
                <button 
                  onClick={() => { setShowSetup(false); }}
                  className="text-xs text-blueprint/50 hover:text-blueprint hover:scale-105 active:scale-95 transition-all uppercase"
                >
                  [CLOSE]
                </button>
              )}
            </div>

            {/* Content Form */}
            <div className="flex-1 overflow-y-auto p-6 flex flex-col space-y-6">
              {/* Preset buttons */}
              <div className="space-y-2">
                <label className="text-[10px] text-blueprint/60 uppercase tracking-widest block font-sans font-bold">MODEL PROVIDER PRESET</label>
                <div className="grid grid-cols-3 gap-2">
                  <button 
                    type="button" 
                    onClick={() => applyPreset('gemini')}
                    className="py-2 btn-sharp text-[10px]"
                  >
                    Google Gemini
                  </button>
                  <button 
                    type="button" 
                    onClick={() => applyPreset('openai')}
                    className="py-2 btn-sharp text-[10px]"
                  >
                    OpenAI GPT
                  </button>
                  <button 
                    type="button" 
                    onClick={() => applyPreset('ollama')}
                    className="py-2 btn-sharp text-[10px]"
                  >
                    Local Ollama
                  </button>
                </div>
              </div>

              {/* Endpoint Base */}
              <div className="space-y-1.5">
                <label className="text-[10px] text-blueprint/60 uppercase tracking-widest block font-sans font-bold">API ENDPOINT BASE URL</label>
                <input 
                  type="text" 
                  value={apiBase}
                  onChange={(e) => setApiBase(e.target.value)}
                  placeholder="e.g., https://api.openai.com/v1"
                  className="w-full bg-void-deep/90 border border-blueprint/15 px-4 py-2 text-xs text-blueprint placeholder-blueprint/30 focus:border-blueprint focus:outline-none focus:ring-1 focus:ring-blueprint/25 transition-all"
                />
              </div>

              {/* API Key */}
              <div className="space-y-1.5">
                <label className="text-[10px] text-blueprint/60 uppercase tracking-widest block font-sans font-bold">API CONFIGURATION KEY</label>
                <input 
                  type="password" 
                  value={apiKey}
                  onChange={(e) => setApiKey(e.target.value)}
                  placeholder="Enter API credential token..."
                  className="w-full bg-void-deep/90 border border-blueprint/15 px-4 py-2 text-xs text-blueprint placeholder-blueprint/30 focus:border-blueprint focus:outline-none focus:ring-1 focus:ring-blueprint/25 transition-all"
                />
              </div>

              {/* Model Select */}
              <div className="space-y-1.5">
                <label className="text-[10px] text-blueprint/60 uppercase tracking-widest block font-sans font-bold">TARGET AI MODEL SELECT</label>
                <input 
                  type="text" 
                  value={modelName}
                  onChange={(e) => setModelName(e.target.value)}
                  placeholder="e.g., gemini-1.5-flash or gpt-4o"
                  className="w-full bg-void-deep/90 border border-blueprint/15 px-4 py-2 text-xs text-blueprint placeholder-blueprint/30 focus:border-blueprint focus:outline-none focus:ring-1 focus:ring-blueprint/25 transition-all"
                />
              </div>

              {/* Soul Editor */}
              <div className="space-y-1.5 flex-1 flex flex-col">
                <label className="text-[10px] text-blueprint/60 uppercase tracking-widest block font-sans font-bold">AGENT DIRECTIVE SYSTEM CORE (soul.md)</label>
                <textarea 
                  value={soul}
                  onChange={(e) => setSoul(e.target.value)}
                  placeholder="Define your JIT Agent instructions..."
                  className="flex-1 w-full bg-void-deep/90 border border-blueprint/15 px-4 py-3 text-[11px] text-ink/90 font-mono placeholder-blueprint/30 focus:border-blueprint focus:outline-none focus:ring-1 focus:ring-blueprint/25 resize-none leading-relaxed transition-all"
                />
              </div>
            </div>

            {/* Footer Actions */}
            <div className="h-16 border-t border-blueprint/15 flex w-full">
              <button
                type="button"
                onClick={handleSaveSetup}
                disabled={!apiBase || !modelName}
                className="w-full h-full btn-cobalt active:scale-95 text-ink font-sans font-bold tracking-widest text-xs uppercase flex items-center justify-center gap-2 disabled:opacity-40 disabled:cursor-not-allowed"
              >
                <Cpu size={14} />
                COMPILE & INITIALIZE SYSTEM
              </button>
            </div>

          </div>
        </div>
      )}

    </div>
  );
}