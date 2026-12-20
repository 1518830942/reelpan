import { useState } from 'react';
import { ChevronDown, ChevronRight, FileVideo, Folder, FolderOpen } from 'lucide-react';
import type { FileNode } from '../types';
import { formatBytes } from '../utils/drives';

interface FileTreeNodeProps {
  node: FileNode;
  depth?: number;
}

function FileTreeNode({ node, depth = 0 }: FileTreeNodeProps) {
  const [expanded, setExpanded] = useState(depth < 2);
  const hasChildren = Array.isArray(node.children) && node.children.length > 0;
  const sizeText = formatBytes(node.size, node.size_label);

  if (node.is_dir) {
    return (
      <div className="min-w-0">
        <button
          type="button"
          onClick={() => setExpanded((v) => !v)}
          style={{ paddingLeft: `${depth * 16 + 8}px` }}
          className="flex w-full min-w-0 items-center justify-between gap-2 rounded-lg py-1.5 pr-2 text-left text-sm text-slate-800 hover:bg-slate-100 dark:text-slate-200 dark:hover:bg-slate-800/70"
        >
          <span className="flex min-w-0 items-center gap-1.5">
            {expanded ? (
              <ChevronDown className="h-3.5 w-3.5 shrink-0 text-slate-400" />
            ) : (
              <ChevronRight className="h-3.5 w-3.5 shrink-0 text-slate-400" />
            )}
            {expanded ? (
              <FolderOpen className="h-4 w-4 shrink-0 text-amber-500" />
            ) : (
              <Folder className="h-4 w-4 shrink-0 text-amber-500" />
            )}
            <span className="min-w-0 font-medium break-words">{node.name}</span>
          </span>
          {hasChildren ? (
            <span className="shrink-0 text-xs text-slate-400">
              {node.children!.length} 项
            </span>
          ) : null}
        </button>

        {expanded && hasChildren ? (
          <div className="space-y-0.5">
            {node.children!.map((child, idx) => (
              <FileTreeNode
                key={`${child.name}-${idx}`}
                node={child}
                depth={depth + 1}
              />
            ))}
          </div>
        ) : null}
      </div>
    );
  }

  return (
    <div
      style={{ paddingLeft: `${depth * 16 + 26}px` }}
      className="flex min-w-0 items-center justify-between gap-3 rounded-lg py-1.5 pr-2 text-sm text-slate-700 hover:bg-slate-50 dark:text-slate-300 dark:hover:bg-slate-800/40"
    >
      <span className="flex min-w-0 items-center gap-1.5">
        <FileVideo className="h-4 w-4 shrink-0 text-brand-500/80" />
        <span className="min-w-0 break-words">{node.name}</span>
      </span>
      {sizeText ? (
        <span className="shrink-0 font-mono text-xs text-slate-400">
          {sizeText}
        </span>
      ) : null}
    </div>
  );
}

export function FileTreeView({ files }: { files: FileNode[] }) {
  if (!files || files.length === 0) {
    return null;
  }
  return (
    <div className="max-h-96 overflow-y-auto rounded-xl border border-slate-200/80 bg-slate-50/60 p-2 dark:border-slate-800 dark:bg-slate-900/50">
      {files.map((node, idx) => (
        <FileTreeNode key={`${node.name}-${idx}`} node={node} depth={0} />
      ))}
    </div>
  );
}
