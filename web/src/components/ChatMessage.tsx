import ReactMarkdown from 'react-markdown';
import { Prism as SyntaxHighlighter } from 'react-syntax-highlighter';
import { oneDark, oneLight } from 'react-syntax-highlighter/dist/esm/styles/prism';
import { GitBranch, AlertTriangle, Info } from 'lucide-react';
import { useTheme } from '../useTheme';

interface Props {
  role: 'user' | 'assistant' | 'tool';
  content: string;
  index: number;
  isStreaming: boolean;
  onBranch?: (index: number) => void;
}

function classifyContent(content: string): 'error' | 'notification' | 'normal' {
  if (content.startsWith('[SYSTEM_ERROR:') || content.startsWith('[NETWORK_ERROR:')) return 'error';
  if (content.startsWith('[SYSTEM_NOTIFICATION:')) return 'notification';
  return 'normal';
}

export default function ChatMessage({ role, content, index, isStreaming, onBranch }: Props) {
  const theme = useTheme();
  const kind = role === 'assistant' ? classifyContent(content) : 'normal';

  const codeBlockStyle = {
    background: theme === 'light' ? 'rgba(245, 248, 255, 0.9)' : 'rgba(8, 13, 25, 0.9)',
    border: theme === 'light' ? '1px solid rgba(27, 88, 255, 0.15)' : '1px solid rgba(96, 165, 250, 0.15)',
    borderRadius: 0,
    fontSize: '11px',
    margin: '8px 0',
  };

  if (kind === 'error') {
    return (
      <div className="flex flex-col items-start animate-slide-in">
        <div className="text-[10px] text-red-400/60 uppercase tracking-widest mb-1 flex items-center gap-1.5">
          <AlertTriangle size={10} />
          SYSTEM ERROR
        </div>
        <div className="p-3 max-w-[90%] border border-red-500/40 bg-red-900/10 text-red-400 text-xs font-mono whitespace-pre-wrap leading-relaxed">
          {content.replace(/^\[SYSTEM_ERROR: /, '').replace(/^\[NETWORK_ERROR: /, '').replace(/\]$/, '')}
        </div>
      </div>
    );
  }

  if (kind === 'notification') {
    return (
      <div className="flex flex-col items-start animate-slide-in">
        <div className="text-[10px] text-blueprint/60 uppercase tracking-widest mb-1 flex items-center gap-1.5">
          <Info size={10} />
          SYSTEM
        </div>
        <div className="p-3 max-w-[90%] border border-blueprint/20 bg-blueprint/5 text-blueprint/80 text-xs font-mono whitespace-pre-wrap leading-relaxed">
          {content.replace(/^\[SYSTEM_NOTIFICATION: /, '').replace(/\]$/, '')}
        </div>
      </div>
    );
  }

  return (
    <div className={`flex flex-col group animate-slide-in ${role === 'user' ? 'items-end' : 'items-start'}`}>
      <div className="text-[10px] text-blueprint/40 uppercase tracking-widest mb-1 flex items-center gap-1.5">
        {role === 'user' ? 'USER // COMM' : 'FORMA // DAEMON'}
        {onBranch && (
          <button
            onClick={() => onBranch(index)}
            className="opacity-0 group-hover:opacity-100 transition-opacity ml-2 text-blueprint/60 hover:text-blueprint flex items-center gap-1"
            title="Branch conversation from here"
          >
            <GitBranch size={9} />
            BRANCH
          </button>
        )}
      </div>
      <div className={`p-4 max-w-[90%] leading-relaxed ${
        role === 'user'
          ? 'bg-blueprint/5 border border-blueprint/20 text-blueprint text-sm font-mono'
          : 'glass-panel glass-panel-accent text-ink text-sm'
      } crosshairs relative`}>
        {role === 'user' ? (
          <span className="whitespace-pre-wrap">{content}</span>
        ) : content ? (
          <ReactMarkdown
            components={{
              code({ className, children }) {
                const language = /language-(\w+)/.exec(className || '')?.[1];
                if (language) {
                  return (
                    <SyntaxHighlighter
                      language={language}
                      style={theme === 'light' ? oneLight : oneDark}
                      customStyle={codeBlockStyle}
                    >
                      {String(children).replace(/\n$/, '')}
                    </SyntaxHighlighter>
                  );
                }
                return (
                  <code className="bg-void-deep/80 border border-blueprint/20 px-1.5 py-0.5 text-[11px] text-blueprint font-mono">
                    {children}
                  </code>
                );
              },
              pre({ children }) {
                return <div className="my-2">{children}</div>;
              },
              p({ children }) {
                return <p className="mb-2 last:mb-0 leading-relaxed">{children}</p>;
              },
              ul({ children }) {
                return <ul className="list-disc list-inside mb-2 space-y-1">{children}</ul>;
              },
              ol({ children }) {
                return <ol className="list-decimal list-inside mb-2 space-y-1">{children}</ol>;
              },
              li({ children }) {
                return <li className="text-ink/90">{children}</li>;
              },
              strong({ children }) {
                return <strong className="text-blueprint font-bold">{children}</strong>;
              },
              h1({ children }) {
                return <h1 className="text-blueprint font-black uppercase tracking-wider text-base mb-2 mt-3">{children}</h1>;
              },
              h2({ children }) {
                return <h2 className="text-blueprint font-bold uppercase tracking-wide text-sm mb-2 mt-3">{children}</h2>;
              },
              h3({ children }) {
                return <h3 className="text-blueprint font-bold text-xs mb-1 mt-2 uppercase">{children}</h3>;
              },
              blockquote({ children }) {
                return <blockquote className="border-l-2 border-blueprint/40 pl-3 my-2 text-ink/70 italic">{children}</blockquote>;
              },
              hr() {
                return <hr className="border-blueprint/20 my-3" />;
              },
            }}
          >
            {content}
          </ReactMarkdown>
        ) : isStreaming ? (
          <span className="inline-block w-2 h-4 bg-blueprint animate-pulse" />
        ) : null}
      </div>
    </div>
  );
}
