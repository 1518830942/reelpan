import { useEffect, useState } from 'react';
import { Copy, QrCode, ShieldAlert, X } from 'lucide-react';
import { useModalRegistration } from '../context/UIContext';
import { useToast } from '../context/ToastContext';
import { copyTextToClipboard } from '../utils/clipboard';
import { isSafeShareUrl } from '../utils/urlSafety';

interface QrModalProps {
  open: boolean;
  title: string;
  shareUrl: string;
  passcode?: string;
  driveLabel?: string;
  onClose: () => void;
}

/**
 * 随时可关闭的二维码弹窗：
 * - 按需懒加载 qrcode 库生成高清二维码
 * - 永远提供右上角 × 关闭按钮、点击遮罩关闭、以及按 Escape 键关闭
 */
export function QrModal({
  open,
  title,
  shareUrl,
  passcode,
  driveLabel,
  onClose,
}: QrModalProps) {
  useModalRegistration(open);
  const { showToast } = useToast();
  const [dataUrl, setDataUrl] = useState<string>('');
  const [loading, setLoading] = useState(false);
  const [qrError, setQrError] = useState('');

  const safe = isSafeShareUrl(shareUrl);

  useEffect(() => {
    if (!open) return;
    const handleKey = (e: KeyboardEvent) => {
      if (e.isComposing || e.keyCode === 229) return;
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        onClose();
      }
    };
    window.addEventListener('keydown', handleKey);
    return () => window.removeEventListener('keydown', handleKey);
  }, [open, onClose]);

  useEffect(() => {
    if (!open) {
      setDataUrl('');
      setQrError('');
      return;
    }
    if (!safe) {
      setDataUrl('');
      setQrError('该链接协议不安全，已拦截二维码生成');
      return;
    }

    let cancelled = false;
    setLoading(true);
    setQrError('');

    import('qrcode')
      .then((mod) => {
        const toDataURL = mod.toDataURL ?? mod.default?.toDataURL;
        if (typeof toDataURL !== 'function') {
          throw new Error('二维码模块加载异常');
        }
        return toDataURL(shareUrl.trim(), {
          width: 240,
          margin: 2,
          errorCorrectionLevel: 'M',
          color: {
            dark: '#0f172a',
            light: '#ffffff',
          },
        });
      })
      .then((generated: string) => {
        if (!cancelled) {
          setDataUrl(generated);
          setLoading(false);
        }
      })
      .catch(() => {
        if (!cancelled) {
          setQrError('二维码生成失败，请直接复制链接打开');
          setLoading(false);
        }
      });

    return () => {
      cancelled = true;
    };
  }, [open, shareUrl, safe]);

  if (!open) return null;

  const handleCopyCode = async () => {
    if (!passcode) return;
    const ok = await copyTextToClipboard(passcode);
    showToast(ok ? `已复制提取码 ${passcode}` : '复制失败，请手动长按复制', ok ? 'success' : 'error');
  };

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label="手机扫码打开网盘"
      data-testid="qr-modal-backdrop"
      onClick={onClose}
      className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/60 p-4 backdrop-blur-xs"
    >
      <div
        onClick={(e) => e.stopPropagation()}
        className="relative w-full max-w-sm rounded-2xl border border-slate-200 bg-white p-5 shadow-2xl dark:border-slate-800 dark:bg-[#141821]"
      >
        <div className="flex items-start justify-between gap-3">
          <div className="min-w-0">
            <div className="flex items-center gap-1.5 text-sm font-semibold text-slate-900 dark:text-slate-100">
              <QrCode className="h-4 w-4 text-brand-600 dark:text-brand-400" />
              <span>手机扫码直达{driveLabel ? ` · ${driveLabel}` : ''}</span>
            </div>
            <p className="mt-1 line-clamp-2 text-xs text-slate-500 dark:text-slate-400 break-words">
              {title}
            </p>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="关闭二维码弹窗"
            className="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border border-slate-200 text-slate-500 transition-colors hover:bg-slate-100 hover:text-slate-800 dark:border-slate-700 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-slate-100"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="mt-4 flex flex-col items-center justify-center rounded-xl border border-slate-100 bg-slate-50 p-4 dark:border-slate-800/80 dark:bg-slate-900/60">
          {loading ? (
            <div className="flex h-56 w-56 items-center justify-center text-sm text-slate-500">
              正在生成二维码…
            </div>
          ) : qrError ? (
            <div className="flex h-48 flex-col items-center justify-center gap-2 px-4 text-center text-sm text-rose-600 dark:text-rose-400">
              <ShieldAlert className="h-7 w-7" />
              <span>{qrError}</span>
            </div>
          ) : dataUrl ? (
            <img
              src={dataUrl}
              alt={`${title} 分享链接二维码`}
              className="h-56 w-56 rounded-lg bg-white p-2 shadow-xs"
            />
          ) : null}

          {passcode ? (
            <div className="mt-3 flex w-full items-center justify-between rounded-lg border border-amber-200/80 bg-amber-50/80 px-3 py-2 dark:border-amber-500/25 dark:bg-amber-500/10">
              <span className="text-xs text-amber-800 dark:text-amber-200">
                提取码：<strong className="font-mono text-sm">{passcode}</strong>
              </span>
              <button
                type="button"
                onClick={handleCopyCode}
                className="inline-flex items-center gap-1 rounded-md bg-white px-2 py-1 text-xs font-medium text-amber-800 shadow-2xs hover:bg-amber-100 dark:bg-slate-800 dark:text-amber-200 dark:hover:bg-slate-700"
              >
                <Copy className="h-3 w-3" />
                复制码
              </button>
            </div>
          ) : null}
        </div>

        <p className="mt-3 text-center text-xs text-slate-500 dark:text-slate-400">
          使用网盘 App 或手机相机直接扫码保存，随时点右上角 × 或按 Esc 关闭
        </p>
      </div>
    </div>
  );
}
