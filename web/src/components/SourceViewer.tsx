import { useState, useEffect } from 'react';
import { Prism as SyntaxHighlighter } from 'react-syntax-highlighter';
import { oneDark, oneLight } from 'react-syntax-highlighter/dist/esm/styles/prism';
import { Code2, X, Download } from 'lucide-react';
import { useTheme } from '../useTheme';

const API_BASE = 'http://localhost:4141';

const EXT_LANGUAGE: Record<string, string> = {
  go: 'go', py: 'python', sh: 'bash', js: 'javascript', ts: 'typescript',
  yaml: 'yaml', yml: 'yaml', json: 'json', html: 'html', md: 'markdown',
  rb: 'ruby', rs: 'rust',
};

function langFromFilename(name: string): string {
  const ext = name.split('.').pop() || '';
  return EXT_LANGUAGE[ext] || 'text';
}

interface Props {
  toolName: string;
  onClose: () => void;
}

export default function SourceViewer({ toolName, onClose }: Props) {
  const theme = useTheme();
  const [files, setFiles] = useState<Record<string, string>>({});
  const [activeFile, setActiveFile] = useState<string>('');
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');

  useEffect(() => {
    fetch(`${API_BASE}/api/tools/source/${encodeURIComponent(toolName)}`)
      .then(r => r.json())
      .then((data: { files: Record<string, string> }) => {
        setFiles(data.files || {});
        const firstFile = Object.keys(data.files || {})[0] || '';
        setActiveFile(firstFile);
        setLoading(false);
      })
      .catch(err => {
        setError(err.message);
        setLoading(false);
      });
  }, [toolName]);

  const fileNames = Object.keys(files).sort((a, b) => {
    const order = ['manifest.yaml', 'manifest.yml'];
    const ai = order.indexOf(a), bi = order.indexOf(b);
    if (ai !== -1 && bi === -1) return -1;
    if (bi !== -1 && ai === -1) return 1;
    return a.localeCompare(b);
  });

  const exportTool = () => {
    window.open(`${API_BASE}/api/tools/export/${encodeURIComponent(toolName)}`, '_blank');
  };

  return (
    <div className="fixed inset-0 z-50 bg-void-deep/85 backdrop-blur-md flex items-center justify-center p-6 animate-fade-in">
      <div className="w-[800px] max-h-[85vh] glass-panel border-blueprint flex flex-col animate-scale-in overflow-hidden">
        {/* Header */}
        <div className="h-12 border-b border-blueprint/15 flex items-center justify-between px-5 bg-void-light/80 flex-shrink-0">
          <div className="flex items-center gap-2.5 text-blueprint">
            <Code2 size={13} />
            <span className="font-sans font-black text-xs uppercase tracking-widest text-glow">
              SOURCE // {toolName}
            </span>
          </div>
          <div className="flex items-center gap-2">
            <button
              onClick={exportTool}
              className="flex items-center gap-1.5 text-[10px] uppercase border border-blueprint/20 px-2.5 py-1 text-blueprint/60 hover:text-blueprint hover:border-blueprint/50 transition-all"
              title="Export as .tar.gz"
            >
              <Download size={10} />
              EXPORT
            </button>
            <button onClick={onClose} className="text-blueprint/50 hover:text-blueprint transition-colors p-1">
              <X size={14} />
            </button>
          </div>
        </div>

        {/* File tabs */}
        {fileNames.length > 0 && (
          <div className="flex border-b border-blueprint/10 bg-void-deep/60 overflow-x-auto flex-shrink-0">
            {fileNames.map(name => (
              <button
                key={name}
                onClick={() => setActiveFile(name)}
                className={`px-4 py-2 text-[10px] uppercase tracking-wider font-bold whitespace-nowrap border-r border-blueprint/10 transition-all ${
                  activeFile === name
                    ? 'bg-blueprint/10 text-blueprint border-b-2 border-b-blueprint'
                    : 'text-blueprint/40 hover:text-blueprint/70 hover:bg-blueprint/5'
                }`}
              >
                {name}
              </button>
            ))}
          </div>
        )}

        {/* Content */}
        <div className="flex-1 overflow-auto">
          {loading ? (
            <div className="p-6 text-blueprint/50 text-xs uppercase tracking-widest">Loading source files...</div>
          ) : error ? (
            <div className="p-6 text-red-400 text-xs">{error}</div>
          ) : activeFile && files[activeFile] ? (
            <SyntaxHighlighter
              language={langFromFilename(activeFile)}
              style={theme === 'light' ? oneLight : oneDark}
              customStyle={{
                background: 'transparent',
                margin: 0,
                padding: '16px',
                fontSize: '12px',
                minHeight: '100%',
              }}
              showLineNumbers
            >
              {files[activeFile]}
            </SyntaxHighlighter>
          ) : (
            <div className="p-6 text-blueprint/30 text-xs uppercase">No files found.</div>
          )}
        </div>
      </div>
    </div>
  );
}
